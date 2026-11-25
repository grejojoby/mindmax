#!/usr/bin/env python3
"""Verify Markdown folder import end to end against a newly owned disposable database only."""

import base64
import io
import json
import os
import re
import secrets
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
import uuid
import zipfile

from auth_smoke import request, require, session_cookie, stop
from smoke import (
    ROOT, IMAGE, DOCKER, docker, wait_for, unused_loopback_port,
    cleanup_container, check_status,
)

# The fixture's asset files are placeholders the converter tests never open; the server's attachment
# validation needs real content, so the smoke test swaps in a valid 1x1 PNG and a minimal PDF.
PNG = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==")
PDF = b"%PDF-1.4\n1 0 obj<</Type/Catalog>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n"
REAL = {".png": PNG, ".pdf": PDF}

VAULT = ROOT / "internal" / "portability" / "markdown" / "testdata" / "vault"
NOTE_LINK = re.compile(r"^#note=([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$")


def vault_zip():
    """The fixture vault, zipped under one shared folder, including .obsidian (which must be skipped)."""
    buffer = io.BytesIO()
    with zipfile.ZipFile(buffer, "w", zipfile.ZIP_DEFLATED) as archive:
        for path in sorted(VAULT.rglob("*")):
            if path.is_file():
                name = "vault/" + path.relative_to(VAULT).as_posix()
                if path.suffix in REAL:
                    archive.writestr(name, REAL[path.suffix])
                else:
                    archive.write(path, name)
    return buffer.getvalue()


def upload(base, cookie, import_id, body, name="vault.zip"):
    headers = {"Content-Type": "application/octet-stream", "Origin": base,
               "X-Filename": urllib.request.quote(name), "Cookie": cookie}
    req = urllib.request.Request(f"{base}/api/v1/imports/{import_id}", data=body, headers=headers, method="PUT")
    try:
        result = urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=30)
    except urllib.error.HTTPError as error:
        result = error
    with result:
        return result.status, json.loads(result.read(1 << 20))


def note_links(node):
    """Every link href inside a note document."""
    if isinstance(node, dict):
        for mark in node.get("marks", []):
            if mark.get("type") == "link":
                yield mark["attrs"]["href"]
        for value in node.values():
            yield from note_links(value)
    elif isinstance(node, list):
        for value in node:
            yield from note_links(value)


def main():
    binary = ROOT / "dist" / "mindmax"
    require(binary.is_file(), "Run scripts/build.sh before this smoke test")
    ownership = uuid.uuid4().hex
    name = "mindmax-import-smoke-" + ownership[:12]
    server = None
    environment = {key: value for key, value in os.environ.items()
                   if not key.startswith("PG") and not key.startswith("MINDMAX_")}
    data_dir = tempfile.TemporaryDirectory(prefix="mindmax-smoke-data-")
    environment["MINDMAX_DATA_DIR"] = data_dir.name
    password = secrets.token_hex(24)
    port = unused_loopback_port()
    base = f"http://127.0.0.1:{port}"
    environment["MINDMAX_PUBLIC_URL"] = base

    try:
        database_port = unused_loopback_port()
        container = docker(
            "run", "--detach", "--pull=never", "--name", name,
            "--label", f"dev.mindmax.smoke={ownership}", "--cpus=2", "--memory=1g",
            "--memory-swap=1g", "--shm-size=128m", "--volume", "/var/lib/postgresql/data",
            "--publish", f"127.0.0.1:{database_port}:5432",
            "--env", "POSTGRES_DB=mindmax_smoke", "--env", "POSTGRES_USER=mindmax_smoke",
            "--env", f"POSTGRES_PASSWORD={password}", IMAGE,
        )
        binding = json.loads(docker("inspect", container))[0]["NetworkSettings"]["Ports"]["5432/tcp"][0]
        require(binding["HostIp"] == "127.0.0.1", "Scratch database must bind only to loopback")
        environment["MINDMAX_DATABASE_URL"] = (
            f"postgres://mindmax_smoke:{password}@127.0.0.1:{binding['HostPort']}/mindmax_smoke?sslmode=disable")

        def database_started():
            result = subprocess.run(
                [DOCKER, "exec", container, "pg_isready", "-h", "127.0.0.1", "-U", "mindmax_smoke", "-d", "mindmax_smoke"],
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=5,
            )
            return result.returncode == 0

        wait_for(database_started, "scratch database startup")
        migrated = subprocess.run([str(binary), "migrate"], cwd=ROOT, env=environment,
                                  stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=60)
        require(migrated.returncode == 0, "Scratch import migration failed")
        server = subprocess.Popen(
            [str(binary), "serve", "-listen", f"127.0.0.1:{port}"],
            cwd=ROOT, env=environment, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
        )
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "scratch import server")
        code, _, headers = request(base, "/api/v1/setup", {
            "name": "Import Smoke Owner", "email": "import@example.invalid",
            "password": "Scratch-only-" + secrets.token_hex(20), "workspaceName": "Scratch Import",
        })
        require(code == 201, "Scratch import account setup failed")
        cookie = session_cookie(headers)

        def api(path, data=None, method=None):
            return request(base, path, data, cookie=cookie, method=method)

        body = vault_zip()
        import_id = str(uuid.uuid4())
        path = "/api/v1/imports/" + import_id

        require(request(base, path)[0] == 401, "Anonymous import status must require a session")
        require(upload(base, "", import_id, body)[0] == 401, "Anonymous import upload must require a session")
        require(api("/api/v1/imports/" + str(uuid.uuid4()))[0] == 404, "Unknown import must be 404")
        code, value = upload(base, cookie, str(uuid.uuid4()), b"not a zip")
        require(code == 422 and value.get("code") == "archive_rejected", "A non-zip must be rejected")

        code, value = upload(base, cookie, import_id, body)
        require(code == 202 and value["id"] == import_id, "Upload must be accepted")

        def finished():
            return api(path)[1]["state"] != "running"

        wait_for(finished, "import to finish")
        code, status, _ = api(path)
        require(code == 200 and status["state"] == "done", "Import must finish as done")
        report = status["report"]
        require(report["state"] == "done" and report["importId"] == import_id, "Report must describe this import")

        # Home, Projects, Alpha, "Alpha plan", Retro, Journal, Daily, Templates, T (folders: 4)
        require(report["notes"] == 9 and report["folders"] == 4 and report["converted"] == 9,
                "Unexpected note counts: " + json.dumps({k: report[k] for k in ("notes", "folders", "converted")}))
        require(report["attached"] == 3, "The vault's two images and PDF must be attached")
        require(report["needsReview"] >= 1 and "unresolved-link" in report.get("counts", {}),
                "The unresolved [[Ghost note]] must need review")
        require(any(".obsidian" in item["Path"] for item in report.get("skipped", [])), ".obsidian must be reported as skipped")
        require(report.get("reportNoteId") and report.get("firstNoteId"), "Report and first note IDs are expected")

        # Hierarchy through the navigation API.
        def children(parent=None):
            suffix = "?parentId=" + parent if parent else ""
            return api("/api/v1/navigation" + suffix)[1]["items"]

        by_title = lambda items: {item["title"]: item for item in items}
        top = by_title(children())
        for title in ("Home", "Projects", "Journal", "Templates"):
            require(title in top, "Missing top-level imported note " + title)
        require("Import report — vault.zip" in top, "The report note must be top level")
        require(".obsidian" not in top and "app" not in top, ".obsidian must be skipped")
        require(report["reportNoteId"] == top["Import report — vault.zip"]["id"], "reportNoteId must name the report note")
        projects = by_title(children(top["Projects"]["id"]))
        require("Alpha" in projects, "Alpha must nest under Projects")
        alpha = by_title(children(projects["Alpha"]["id"]))
        require({"Alpha plan", "Retro"} <= set(alpha), "Alpha plan and Retro must nest under Alpha")
        require("Daily 2026-11-01" in by_title(children(top["Journal"]["id"])), "Daily note must nest under Journal")

        # The report note is a real note and lists the findings.
        code, value, _ = api("/api/v1/notes/" + report["reportNoteId"])
        require(code == 200 and value["note"]["schemaVersion"] == 2, "Report note must be readable (tables, schema 2)")

        # A converted note's links point at notes that exist.
        code, value, _ = api("/api/v1/notes/" + top["Home"]["id"])
        require(code == 200, "Imported Home note must be readable")
        targets = [m.group(1) for m in map(NOTE_LINK.match, note_links(value["note"]["content"])) if m]
        require(len(targets) >= 3, "Home must link to Projects, Plan and the daily note by #note= targets")
        for target in targets:
            require(api("/api/v1/notes/" + target)[0] == 200, "Link target must be an existing note")
        require(top["Projects"]["id"] in targets, "[[Projects]] must link to the Projects note")

        # Retry of the same upload is idempotent.
        code, value = upload(base, cookie, import_id, body)
        require(code == 200 and value["id"] == import_id and value["state"] == "done", "Retry must return the existing status")
        require(len(children()) == len(top), "Retry must not create more notes")
        listing = api("/api/v1/imports")[1]["imports"]
        require(len([i for i in listing if i["id"] == import_id]) == 1, "Retry must not create a second import")

        # Rollback trashes exactly the import's notes, and is idempotent.
        code, value, _ = api(path + "/rollback", {}, "POST")
        require(code == 200 and value["state"] == "rolled-back", "Rollback must succeed")
        require(api(path + "/rollback", {}, "POST")[0] == 200, "Rollback must be idempotent")
        require(api("/api/v1/notes/" + top["Home"]["id"])[0] == 404, "Rolled-back notes must be trashed")
        require(api("/api/v1/notes/" + report["reportNoteId"])[0] == 404, "The report note must be trashed too")
        require(children() == [], "Nothing imported may remain in the tree")
        code, trash, _ = api("/api/v1/recovery/trash")
        require(code == 200 and len(trash["notes"]) >= 9, "Rolled-back notes must be recoverable from Trash")
        require(api(path + "/resume", {}, "POST")[0] == 409, "A rolled-back import cannot resume")
        stop(server)
        print("Markdown import upload, hierarchy, links, report, retry and rollback passed.", flush=True)
    finally:
        try:
            stop(server)
        finally:
            cleanup_container(name, ownership)
            data_dir.cleanup()


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, OSError, subprocess.SubprocessError, ValueError, KeyError) as error:
        message = str(error) if isinstance(error, RuntimeError) else type(error).__name__
        raise SystemExit("Import smoke failed: " + message)

#!/usr/bin/env python3
"""Verify note recovery only against a newly owned disposable database."""

import json
import os
import secrets
import subprocess
import tempfile
import uuid
import urllib.error
import urllib.request

from auth_smoke import request, require, session_cookie, stop
from smoke import (
    ROOT, IMAGE, DOCKER, GO, docker, wait_for, unused_loopback_port,
    cleanup_container, check_status,
)


def main():
    binary = ROOT / "dist" / "mindmax"
    require(binary.is_file(), "Run scripts/build.sh before this smoke test")
    ownership = uuid.uuid4().hex
    name = "mindmax-recovery-smoke-" + ownership[:12]
    server = None
    environment = {key: value for key, value in os.environ.items()
                   if not key.startswith("PG") and not key.startswith("MINDMAX_")}
    data_dir = tempfile.TemporaryDirectory(prefix="mindmax-smoke-data-")
    environment["MINDMAX_DATA_DIR"] = data_dir.name
    environment.setdefault("GOCACHE", "/private/tmp/mindmax-go-cache")
    environment.setdefault("GOMODCACHE", "/private/tmp/mindmax-go-modcache")
    password = secrets.token_hex(24)
    port = unused_loopback_port()
    base = f"http://127.0.0.1:{port}"
    environment["MINDMAX_PUBLIC_URL"] = base

    def start():
        return subprocess.Popen(
            [str(binary), "serve", "-listen", f"127.0.0.1:{port}"],
            cwd=ROOT, env=environment, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
        )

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
        database_url = f"postgres://mindmax_smoke:{password}@127.0.0.1:{binding['HostPort']}/mindmax_smoke?sslmode=disable"
        environment["MINDMAX_DATABASE_URL"] = database_url
        environment["MINDMAX_RECOVERY_TEST_DATABASE_URL"] = database_url

        def database_started():
            result = subprocess.run(
                [DOCKER, "exec", container, "pg_isready", "-h", "127.0.0.1", "-U", "mindmax_smoke", "-d", "mindmax_smoke"],
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=5,
            )
            return result.returncode == 0

        wait_for(database_started, "scratch database startup")
        tested = subprocess.run(
            [GO, "test", "-race", "-count=1", "./internal/recovery"],
            cwd=ROOT, env=environment, capture_output=True, text=True, timeout=120,
        )
        require(tested.returncode == 0, "Recovery database integration tests failed; rerun scoped tests for diagnosis")
        remaining = docker(
            "exec", container, "psql", "-U", "mindmax_smoke", "-d", "mindmax_smoke", "-Atc",
            "SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'",
        )
        require(remaining == "0", "Recovery integration tests must leave their scratch database empty")
        print("Recovery database integration tests passed and left the database empty.", flush=True)
        environment["MINDMAX_RECOVERY_UPGRADE_TEST_DATABASE_URL"] = database_url
        upgraded = subprocess.run(
            [GO, "test", "-race", "-count=1", "./internal/database", "-run", "TestRecoveryUpgrade"],
            cwd=ROOT, env=environment, capture_output=True, text=True, timeout=120,
        )
        require(upgraded.returncode == 0, "Recovery upgrade integration test failed")
        remaining = docker("exec", container, "psql", "-U", "mindmax_smoke", "-d", "mindmax_smoke", "-Atc",
                           "SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'")
        require(remaining == "0", "Upgrade integration test must leave its scratch database empty")
        print("Recovery upgrade integration test passed and left the database empty.", flush=True)
        migrated = subprocess.run([str(binary), "migrate"], cwd=ROOT, env=environment,
                                  stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)
        require(migrated.returncode == 0, "Scratch recovery migration failed")
        server = start()
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "recovery server")
        code, _, headers = request(base, "/api/v1/setup", {
            "name": "Recovery Owner", "email": "recovery@example.invalid",
            "password": "Scratch-only-" + secrets.token_hex(20), "workspaceName": "Scratch",
        })
        require(code == 201, "Scratch account setup failed")
        cookie = session_cookie(headers)

        def api(path, data=None, method=None):
            return request(base, path, data, cookie=cookie, method=method)

        def create(title):
            note_id = str(uuid.uuid4())
            payload = {"mutationId": str(uuid.uuid4()), "expectedRevision": 0,
                       "title": title, "schemaVersion": 1,
                       "content": {"type": "doc", "content": [{"type": "paragraph", "attrs": {"id": str(uuid.uuid4())}}]}}
            code, value, _ = api("/api/v1/notes/" + note_id, payload, "PUT")
            require(code == 200 and value["note"]["revision"] == 1, "Note creation failed")
            return note_id, payload, value["note"]

        parent, first_payload, first = create("First version")
        child, _, _ = create("Child")
        grandchild, _, _ = create("Grandchild")
        second_payload = {**first_payload, "mutationId": str(uuid.uuid4()), "expectedRevision": 1, "title": "Second version"}
        require(api("/api/v1/notes/" + parent, second_payload, "PUT")[1]["note"]["revision"] == 2,
                "Second save failed")
        file_id = str(uuid.uuid4())
        content = "name,value\nहिंदी,1\n".encode()

        def raw(method, data=None, target=file_id):
            headers = {"Cookie": cookie, "Origin": base}
            if data is not None:
                headers.update({"Content-Type": "application/octet-stream", "X-Filename": "sample.csv"})
            path = "/api/v1/attachments/" + target + ("?noteId=" + parent if method == "PUT" else "")
            req = urllib.request.Request(base + path, data=data, headers=headers, method=method)
            try:
                response = urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=30)
            except urllib.error.HTTPError as error:
                response = error
            with response:
                return response.status, response.read()

        require(raw("PUT", content)[0] == 200 and raw("GET") == (200, content), "Attachment upload failed")
        prefix = "/api/v1/recovery/" + parent
        code, history, _ = api(prefix + "/history")
        require(code == 200 and history["limit"] == 20 and [v["revision"] for v in history["versions"]] == [1], "History summary is incorrect")
        require(api(prefix + "/history/1")[:2] == (200, {"note": first}), "History preview differs from original")
        restore = {"mutationId": str(uuid.uuid4()), "expectedRevision": 2, "revision": 1}
        result = api(prefix + "/restore-version", restore, "POST")
        require(result[0] == 200 and result[1]["note"]["revision"] == 3 and result[1]["note"]["title"] == first["title"], "Version restore failed")
        require(api(prefix + "/restore-version", restore, "POST")[:2] == result[:2], "Version restore retry changed result")
        require(raw("GET") == (200, content), "History restore changed attachment bytes")
        for item, destination in ((child, parent), (grandchild, child)):
            require(api("/api/v1/navigation/" + item, {"expectedParentId": None, "parentId": destination}, "PATCH")[0] == 200, "Move failed")
        trash = {"mutationId": str(uuid.uuid4()), "expectedRevision": 3}
        result = api(prefix + "/trash", trash, "POST")
        require(result[0] == 200 and result[1]["note"]["revision"] == 4, "Trash failed")
        require(api(prefix + "/trash", trash, "POST")[:2] == result[:2], "Trash retry changed result")
        require(api("/api/v1/notes/" + parent)[0] == 404, "Trashed note readable")
        require(api("/api/v1/notes/" + parent, second_payload, "PUT")[0] == 404, "Old save receipt revived trash")
        require(all(item["id"] != parent for item in api("/api/v1/notes")[1]["notes"]), "Trashed note listed")
        require(api("/api/v1/navigation/" + parent)[0] == 404, "Trashed navigation readable")
        require(api("/api/v1/attachments?noteId=" + parent)[0] == 404, "Trashed attachments listed")
        require(raw("GET")[0] == 404 and raw("PUT", content, str(uuid.uuid4()))[0] == 404, "Trashed attachments accessible")
        root = api("/api/v1/navigation")[1]["items"]
        require(child in [item["id"] for item in root] and parent not in [item["id"] for item in root], "Direct child not promoted to root")
        children = api("/api/v1/navigation?parentId=" + child)[1]["items"]
        require(grandchild in [item["id"] for item in children], "Grandchild did not remain under child")
        code, listing, _ = api("/api/v1/recovery/trash")
        require(code == 200 and len(listing["notes"]) == 1 and listing["notes"][0]["id"] == parent and "content" not in listing["notes"][0], "Trash summary must exclude body")
        restore_trash = {"mutationId": str(uuid.uuid4()), "expectedRevision": 4}
        result = api(prefix + "/restore-trash", restore_trash, "POST")
        require(result[0] == 200 and result[1]["note"]["revision"] == 5, "Trash restore failed")
        require(api(prefix + "/restore-trash", restore_trash, "POST")[:2] == result[:2], "Trash restore retry changed result")
        require(api("/api/v1/navigation/" + parent)[1]["item"]["parentId"] is None, "Restored note must be root")
        stop(server)
        server = start()
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "restarted recovery server")
        require(raw("GET") == (200, content), "Restored attachment bytes did not survive restart")
        require(api("/api/v1/notes/" + parent)[1]["note"]["revision"] == 5, "Restored note did not survive restart")
        print("Recovery history, trash hierarchy, attachment isolation and restart persistence passed.", flush=True)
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
        raise SystemExit("Recovery smoke failed: " + message)

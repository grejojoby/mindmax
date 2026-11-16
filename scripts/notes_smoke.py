#!/usr/bin/env python3
"""Verify persistent notes only against a newly owned disposable database."""

from copy import deepcopy
import json
import os
import secrets
import subprocess
import tempfile
import uuid

from auth_smoke import request, require, session_cookie, stop
from smoke import (
    ROOT, IMAGE, DOCKER, GO, docker, wait_for, unused_loopback_port,
    cleanup_container, check_status,
)


def main():
    binary = ROOT / "dist" / "mindmax"
    require(binary.is_file(), "Run scripts/build.sh before this smoke test")
    ownership = uuid.uuid4().hex
    name = "mindmax-notes-smoke-" + ownership[:12]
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
        environment["MINDMAX_NOTES_TEST_DATABASE_URL"] = database_url

        def database_started():
            result = subprocess.run(
                [DOCKER, "exec", container, "pg_isready", "-h", "127.0.0.1", "-U", "mindmax_smoke", "-d", "mindmax_smoke"],
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=5,
            )
            return result.returncode == 0

        wait_for(database_started, "scratch database startup")
        tested = subprocess.run(
            [GO, "test", "-race", "-count=1", "./internal/notes"],
            cwd=ROOT, env=environment, capture_output=True, text=True, timeout=120,
        )
        require(tested.returncode == 0, "Notes database integration tests failed; rerun scoped tests for diagnosis")
        remaining = docker(
            "exec", container, "psql", "-U", "mindmax_smoke", "-d", "mindmax_smoke", "-Atc",
            "SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'",
        )
        require(remaining == "0", "Notes integration tests must leave their scratch database empty")
        print("Notes database integration tests passed and left the database empty.", flush=True)
        migrated = subprocess.run([str(binary), "migrate"], cwd=ROOT, env=environment,
                                  stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)
        require(migrated.returncode == 0, "Scratch notes migration failed")
        server = start()
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "scratch notes server")
        code, _, headers = request(base, "/api/v1/setup", {
            "name": "Notes Smoke Owner", "email": "notes@example.invalid",
            "password": "Scratch-only-" + secrets.token_hex(20), "workspaceName": "Scratch Notes",
        })
        require(code == 201, "Scratch notes account setup failed")
        cookie = session_cookie(headers)
        note_id = str(uuid.uuid4())
        path = "/api/v1/notes/" + note_id
        content = {"type": "doc", "content": [
            {"type": "heading", "attrs": {"id": str(uuid.uuid4()), "level": 2},
             "content": [{"type": "text", "text": "English हिंदी Hinglish"}]},
            {"type": "paragraph", "attrs": {"id": str(uuid.uuid4())},
             "content": [{"type": "text", "text": "काम karo, ideas लिखो", "marks": [{"type": "bold"}]}]},
        ]}
        payload = {"mutationId": str(uuid.uuid4()), "expectedRevision": 0,
                   "title": "English हिंदी Hinglish", "schemaVersion": 1, "content": content}

        def put(data, **kwargs):
            return request(base, path, data, cookie=cookie, method="PUT", **kwargs)

        require(request(base, "/api/v1/notes")[0] == 401, "Anonymous note list must require a session")
        require(request(base, path)[0] == 401, "Anonymous note reads must require a session")
        require(request(base, path, payload, method="PUT")[0] == 401, "Anonymous note saves must require a session")
        require(put(payload, origin=False)[0] == 403, "Note saves require Origin")
        require(put(payload, origin="http://untrusted.invalid")[0] == 403, "Note saves must reject foreign Origin")
        require(put(payload, host="untrusted.invalid")[0] == 403, "Note saves must reject foreign Host")
        require(request(base, "/api/v1/notes", cookie=cookie)[:2] == (200, {"notes": [], "nextCursor": None}),
                "Rejected requests must leave the notes list empty")
        code, value, _ = put(payload)
        require(code == 200 and value["note"]["revision"] == 1, "New note must acknowledge revision one")
        first = value["note"]
        require(first["id"] == note_id and first["content"] == content and first["title"] == payload["title"],
                "Acknowledged note must preserve Unicode, formatting and block IDs")
        require(put(payload)[:2] == (200, {"note": first}), "Exact save retry must replay the same note")
        require(put({**payload, "title": "Changed reused mutation"})[0] == 409,
                "Reused mutation ID with changed payload must conflict")
        edited_payload = {**payload, "mutationId": str(uuid.uuid4()), "expectedRevision": 1,
                          "title": "Edited हिंदी Hinglish"}
        code, value, _ = put(edited_payload)
        require(code == 200 and value["note"]["revision"] == 2, "Editing revision one must acknowledge revision two")
        saved = value["note"]
        code, conflict, _ = put({**edited_payload, "mutationId": str(uuid.uuid4()), "title": "Stale edit"})
        require(code == 409 and conflict.get("note") == saved, "Stale writes must return the complete current owned note")
        require(put(payload)[0] == 409, "Older accepted mutation must not overwrite a later save")

        invalid = []
        invalid.append({**edited_payload, "schemaVersion": 2})
        unsafe = deepcopy(content)
        unsafe["content"][1]["content"][0]["marks"] = [{"type": "link", "attrs": {"href": "javascript:alert(1)"}}]
        invalid.append({**edited_payload, "content": unsafe})
        duplicate = deepcopy(content)
        duplicate["content"][1]["attrs"]["id"] = duplicate["content"][0]["attrs"]["id"]
        invalid.append({**edited_payload, "content": duplicate})
        unknown = deepcopy(content)
        unknown["content"][0]["attrs"]["unrecognized"] = True
        invalid.append({**edited_payload, "content": unknown})
        invalid.append({**edited_payload, "title": None})
        invalid.append({**edited_payload, "expectedRevision": None})
        for data in invalid:
            candidate = {**data, "mutationId": str(uuid.uuid4())}
            if candidate["expectedRevision"] is not None:
                candidate["expectedRevision"] = 2
            require(put(candidate)[0] == 422,
                    "Unsupported content and null required fields must be rejected")
        for options in ({"origin": False}, {"origin": "http://untrusted.invalid"}, {"host": "untrusted.invalid"}):
            code, forbidden, _ = put(edited_payload, **options)
            require(code == 403 and isinstance(forbidden, dict) and set(forbidden) == {"error"},
                    "Forbidden saves must not reveal a stored note")
        require(request(base, "/api/v1/notes?cursor=invalid", cookie=cookie)[0] == 400, "Invalid list cursors must be rejected")
        require(request(base, "/api/v1/notes/" + str(uuid.uuid4()), cookie=cookie)[0] == 404,
                "Unknown owned note lookup must return 404")

        def persisted():
            require(request(base, path, cookie=cookie)[:2] == (200, {"note": saved}),
                    "Saved note must survive reads and restarts without mutation")
            code, listing, _ = request(base, "/api/v1/notes", cookie=cookie)
            summary = {key: saved[key] for key in ("id", "title", "revision", "updatedAt")}
            require(code == 200 and listing == {"notes": [summary], "nextCursor": None},
                    "Note list must return the persisted summary")

        persisted()
        stop(server)
        server = start()
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "restarted notes server")
        persisted()
        docker("stop", "--time=2", container)
        require(check_status(base, "/healthz", 200, "ok") and check_status(base, "/readyz", 503, "unavailable"),
                "Database interruption must preserve liveness and fail readiness")
        docker("start", container)
        wait_for(database_started, "notes database restart")
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "notes database reconnection")
        persisted()
        stop(server)
        print("Notes API creation, retries, conflicts, validation, Unicode and restart persistence passed.", flush=True)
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
        raise SystemExit("Notes smoke failed: " + message)

#!/usr/bin/env python3
"""Verify private attachments only against a newly owned disposable database."""

from copy import deepcopy
import http.client
import json
import os
import secrets
import subprocess
import tempfile
import time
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
    name = "mindmax-attachments-smoke-" + ownership[:12]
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
        environment["MINDMAX_ATTACHMENTS_TEST_DATABASE_URL"] = database_url

        def database_started():
            result = subprocess.run(
                [DOCKER, "exec", container, "pg_isready", "-h", "127.0.0.1", "-U", "mindmax_smoke", "-d", "mindmax_smoke"],
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=5,
            )
            return result.returncode == 0

        wait_for(database_started, "scratch database startup")
        tested = subprocess.run(
            [GO, "test", "-race", "-count=1", "./internal/attachments"],
            cwd=ROOT, env=environment, capture_output=True, text=True, timeout=120,
        )
        require(tested.returncode == 0, "Attachment database integration tests failed; rerun scoped tests for diagnosis")
        remaining = docker(
            "exec", container, "psql", "-U", "mindmax_smoke", "-d", "mindmax_smoke", "-Atc",
            "SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'",
        )
        require(remaining == "0", "Attachment integration tests must leave their scratch database empty")
        print("Attachment database integration tests passed and left the database empty.", flush=True)
        migrated = subprocess.run([str(binary), "migrate"], cwd=ROOT, env=environment,
                                  stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)
        require(migrated.returncode == 0, "Scratch attachment migration failed")
        server = start()
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "attachment server")
        code, _, headers = request(base, "/api/v1/setup", {
            "name": "Smoke Owner", "email": "attachments@example.invalid",
            "password": "Scratch-only-" + secrets.token_hex(20), "workspaceName": "Scratch",
        })
        require(code == 201, "Scratch account setup failed")
        cookie = session_cookie(headers)
        note = str(uuid.uuid4())
        payload = {"mutationId": str(uuid.uuid4()), "expectedRevision": 0,
                   "title": "Attachment smoke", "schemaVersion": 1,
                   "content": {"type": "doc", "content": [{"type": "paragraph", "attrs": {"id": str(uuid.uuid4())}}]}}
        require(request(base, "/api/v1/notes/" + note, payload, cookie=cookie, method="PUT")[0] == 200,
                "Scratch note creation failed")
        file_id = str(uuid.uuid4())
        path = "/api/v1/attachments/" + file_id
        content = "name,value\nहिंदी,1\n".encode()

        def raw(method, data=None, auth=True, origin=True, filename="sample.csv"):
            headers = {"Origin": base if origin else "http://untrusted.invalid"}
            if auth:
                headers["Cookie"] = cookie
            if data is not None:
                headers.update({"Content-Type": "application/octet-stream", "X-Filename": filename})
            req = urllib.request.Request(base + path + ("?noteId=" + note if method == "PUT" else ""),
                                         data=data, headers=headers, method=method)
            try:
                response = urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=30)
            except urllib.error.HTTPError as error:
                response = error
            with response:
                return response.status, response.read(), response.headers

        require(raw("PUT", content, auth=False)[0] == 401, "Upload requires authentication")
        require(raw("PUT", content, origin=False)[0] == 403, "Upload rejects foreign origin")
        require(raw("PUT", b"\xff")[0] == 422, "Invalid UTF-8 must be rejected")
        require(raw("PUT", content)[0] == 200, "CSV upload failed")
        require(raw("PUT", content)[0] == 200, "Exact upload retry failed")
        require(raw("PUT", b"different")[0] == 409, "Changed retry must conflict")
        require(raw("GET")[1] == content, "Downloaded bytes differ")
        # Exercise the real server deadline, beyond its ordinary 15-second body
        # timeout. Keep the body bounded and pause only this disposable request.
        slow_id = str(uuid.uuid4())
        connection = http.client.HTTPConnection("127.0.0.1", port, timeout=35)
        try:
            connection.putrequest("PUT", "/api/v1/attachments/" + slow_id + "?noteId=" + note)
            for key, value in {"Origin": base, "Cookie": cookie,
                               "Content-Type": "application/octet-stream",
                               "X-Filename": "slow.csv", "Content-Length": str(len(content))}.items():
                connection.putheader(key, value)
            connection.endheaders()
            connection.send(content[:1])
            time.sleep(16)
            connection.send(content[1:])
            response = connection.getresponse()
            require(response.status == 200, "Attachment transfer must survive the ordinary 15-second timeout")
            response.read()
        finally:
            connection.close()
        print("Real attachment transfer passed the ordinary 15-second deadline.", flush=True)
        stop(server)
        server = start()
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "restarted attachment server")
        require(raw("GET")[1] == content, "Attachment bytes must survive server restart")
        maintained = subprocess.run([str(binary), "files-gc"], env=environment,
                                    capture_output=True, text=True, timeout=30)
        require(maintained.returncode == 0, "Attachment maintenance command failed")
        require(raw("GET")[1] == content, "Maintenance must preserve referenced attachment bytes")
        print("Attachment authentication, validation, retries and restart persistence passed.", flush=True)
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
        raise SystemExit("Attachment smoke failed: " + message)

#!/usr/bin/env python3
"""Verify nested navigation only against a newly owned disposable database."""

import json
import os
import secrets
import subprocess
import tempfile
import uuid
import urllib.request

from auth_smoke import request, require, session_cookie, stop
from smoke import (
    ROOT, IMAGE, DOCKER, GO, docker, wait_for, unused_loopback_port,
    cleanup_container, check_status, HTTP,
)


def main():
    binary = ROOT / "dist" / "mindmax"
    require(binary.is_file(), "Run scripts/build.sh before this smoke test")
    ownership = uuid.uuid4().hex
    name = "mindmax-navigation-smoke-" + ownership[:12]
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
        environment["MINDMAX_NAVIGATION_TEST_DATABASE_URL"] = database_url

        def database_started():
            result = subprocess.run(
                [DOCKER, "exec", container, "pg_isready", "-h", "127.0.0.1", "-U", "mindmax_smoke", "-d", "mindmax_smoke"],
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=5,
            )
            return result.returncode == 0

        wait_for(database_started, "scratch database startup")
        tested = subprocess.run(
            [GO, "test", "-race", "-count=1", "./internal/navigation"],
            cwd=ROOT, env=environment, capture_output=True, text=True, timeout=120,
        )
        require(tested.returncode == 0, "Navigation database integration tests failed; rerun scoped tests for diagnosis")
        remaining = docker(
            "exec", container, "psql", "-U", "mindmax_smoke", "-d", "mindmax_smoke", "-Atc",
            "SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'",
        )
        require(remaining == "0", "Navigation integration tests must leave their scratch database empty")
        print("Navigation database integration tests passed and left the database empty.", flush=True)
        migrated = subprocess.run([str(binary), "migrate"], cwd=ROOT, env=environment,
                                  stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)
        require(migrated.returncode == 0, "Scratch navigation migration failed")
        server = start()
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "scratch navigation server")
        code, _, headers = request(base, "/api/v1/setup", {
            "name": "Navigation Smoke Owner", "email": "navigation@example.invalid",
            "password": "Scratch-only-" + secrets.token_hex(20), "workspaceName": "Scratch Navigation",
        })
        require(code == 201, "Scratch navigation account setup failed")
        cookie = session_cookie(headers)
        ids = [str(uuid.uuid4()) for _ in range(3)]
        saved, payloads = {}, {}
        for index, note_id in enumerate(ids):
            payload = {"mutationId": str(uuid.uuid4()), "expectedRevision": 0,
                       "title": ["Parent हिंदी", "Child Hinglish", "Grandchild English"][index],
                       "schemaVersion": 1, "content": {"type": "doc", "content": [
                           {"type": "paragraph", "attrs": {"id": str(uuid.uuid4())},
                            "content": [{"type": "text", "text": "Ideas लिखो, काम karo"}]}]}}
            code, value, _ = request(base, "/api/v1/notes/" + note_id, payload, cookie=cookie, method="PUT")
            require(code == 200 and value["note"]["revision"] == 1, "Scratch note creation failed")
            saved[note_id], payloads[note_id] = value["note"], payload
        parent, child, grandchild = ids

        def api(suffix="", data=None, method=None, **options):
            return request(base, "/api/v1/navigation" + suffix, data, cookie=cookie, method=method, **options)

        def detail(note_id):
            code, value, _ = api("/" + note_id)
            require(code == 200, "Navigation details must be readable")
            return value

        def listing(query=""):
            code, value, _ = api(query)
            require(code == 200 and value["nextCursor"] is None, "Small navigation list must have no cursor")
            return value["items"]

        def move(note_id, expected, destination, status=200):
            result = api("/" + note_id, {"expectedParentId": expected, "parentId": destination}, "PATCH")
            require(result[0] == status, "Move did not return the expected status")
            return result[1]

        def note_bytes(note_id):
            req = urllib.request.Request(base + "/api/v1/notes/" + note_id, headers={"Cookie": cookie})
            with HTTP.open(req, timeout=15) as result:
                require(result.status == 200, "Content GET must remain available")
                return result.read(1 << 20)

        original_bytes = {note_id: note_bytes(note_id) for note_id in ids}
        require(request(base, "/api/v1/navigation")[0] == 401, "Anonymous navigation must require a session")
        require({item["id"] for item in listing()} == set(ids), "Existing notes must start at root")
        for note_id in ids:
            value = detail(note_id)
            require(value["ancestors"] == [] and value["item"]["parentId"] is None
                    and value["item"]["favorite"] is False, "New notes must have default navigation metadata")
        require(listing("?view=recent") == [], "Listing and reading metadata must not create recent history")
        require(listing("?view=favorites") == [], "New notes must not be favorites")
        moved = move(child, None, parent)
        require([item["id"] for item in moved["ancestors"]] == [parent], "Move must return root-to-parent ancestors")
        move(grandchild, None, child)
        expected_ancestors = [parent, child]
        require([item["id"] for item in detail(grandchild)["ancestors"]] == expected_ancestors,
                "Nested note ancestors must be ordered root to parent")
        require([item["id"] for item in listing()] == [parent], "Root list must contain direct children only")
        require([item["id"] for item in listing("?parentId=" + parent)] == [child], "Parent list must contain direct children only")
        replay = move(child, None, parent)
        require(replay == moved, "Replaying the current move must be idempotent")
        move(child, None, None, 409)
        move(parent, None, grandchild, 422)
        move(child, parent, child, 422)
        move(child, parent, str(uuid.uuid4()), 404)
        for value in ({}, {"parentId": None}, {"expectedParentId": parent},
                      {"expectedParentId": parent, "parentId": False},
                      {"expectedParentId": parent, "parentId": None, "ownerId": "untrusted"}):
            require(api("/" + child, value, "PATCH")[0] == 422, "Malformed move bodies must be rejected")
        for options in ({"origin": False}, {"origin": "http://untrusted.invalid"}, {"host": "untrusted.invalid"}):
            code, value, _ = api("/" + child, {"expectedParentId": parent, "parentId": None}, "PATCH", **options)
            require(code == 403 and set(value) == {"error"}, "Browser boundary must reject moves without revealing notes")
        for query in ("?parentId=invalid", "?view=unknown", "?cursor=invalid"):
            require(api(query)[0] == 400, "Invalid navigation query must be rejected")
        code, favorite, _ = api("/" + child + "/favorite", {"favorite": True}, "PUT")
        require(code == 200 and favorite["item"]["favorite"] is True, "Favorite must be stored")
        require(api("/" + child + "/favorite", {"favorite": True}, "PUT")[:2] == (200, favorite),
                "Setting favorite twice must be idempotent")
        require([item["id"] for item in listing("?view=favorites")] == [child], "Favorites view must return favorited notes")
        require(listing("?view=recent") == [], "Favorite and move operations must not create recent history")
        require(api("/" + parent + "/view", {}, "POST")[:2] == (200, {"ok": True}), "Explicit opening must record recent visit")
        require(api("/" + grandchild + "/view", {}, "POST")[:2] == (200, {"ok": True}), "Second explicit visit must succeed")
        require([item["id"] for item in listing("?view=recent")] == [grandchild, parent], "Recent list must order explicit visits newest first")

        def persisted():
            require(detail(child) == favorite, "Hierarchy and favorite must survive restart")
            require([item["id"] for item in detail(grandchild)["ancestors"]] == expected_ancestors,
                    "Subtree hierarchy must persist")
            require([item["id"] for item in listing("?view=recent")] == [grandchild, parent], "Recent visits must persist")
            for note_id in ids:
                require(note_bytes(note_id) == original_bytes[note_id], "Navigation metadata must not change content GET bytes or revisions")
                require(request(base, "/api/v1/notes/" + note_id, payloads[note_id], cookie=cookie, method="PUT")[:2]
                        == (200, {"note": saved[note_id]}), "Navigation metadata must preserve exact latest content retry receipts")

        persisted()
        stop(server)
        server = start()
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "restarted navigation server")
        persisted()
        stop(server)
        print("Navigation hierarchy, moves, favorites, recent visits, content isolation and restart persistence passed.", flush=True)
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
        raise SystemExit("Navigation smoke failed: " + message)

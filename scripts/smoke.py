#!/usr/bin/env python3
"""Exercise the built foundation using only a newly owned disposable database."""

import json
import os
from pathlib import Path
import re
import secrets
import signal
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
import uuid


ROOT = Path(__file__).resolve().parent.parent
IMAGE = "pgvector/pgvector:0.8.1-pg17-bookworm@sha256:3e8b3adfd27b5707128f60956f62a793c3c9326ea8cfaf0eab7adccb5d700b21"
DOCKER = os.environ.get("DOCKER_BINARY", "/usr/local/bin/docker")
GO = os.environ.get("GO_BINARY", "/Users/grejo.j/.gvm/gos/go1.25.5/bin/go")
HTTP = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def docker(*args):
    result = subprocess.run([DOCKER, *args], capture_output=True, text=True, timeout=60)
    if result.returncode:
        # Do not print command arguments, which may contain a scratch credential.
        raise RuntimeError(f"Docker {args[0]} failed")
    return result.stdout.strip()


def wait_for(check, description, seconds=30):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        if check():
            return
        time.sleep(0.2)
    raise RuntimeError(f"Timed out waiting for {description}")


def response(base, path):
    try:
        with HTTP.open(base + path, timeout=3) as result:
            return result.status, result.read(1 << 20), result.headers
    except urllib.error.HTTPError as result:
        return result.code, result.read(1 << 20), result.headers
    except (OSError, urllib.error.URLError):
        return 0, b"", {}


def check_status(base, path, code, status):
    actual, body, _ = response(base, path)
    if actual != code:
        return False
    try:
        return json.loads(body) == {"status": status}
    except (ValueError, UnicodeError):
        return False


def unused_loopback_port():
    with socket.socket() as reservation:
        reservation.bind(("127.0.0.1", 0))
        return reservation.getsockname()[1]


def cleanup_container(name, identity):
    # Inspect the preselected name even if `docker run` failed before returning an ID.
    inspected = subprocess.run(
        [DOCKER, "inspect", name], capture_output=True, text=True, timeout=30,
    )
    if inspected.returncode:
        if "No such object" in inspected.stderr or "No such container" in inspected.stderr:
            return
        raise RuntimeError("Could not verify scratch container cleanup")
    details = json.loads(inspected.stdout)[0]
    if (details.get("Config", {}).get("Labels") or {}).get("dev.mindmax.smoke") != identity:
        raise RuntimeError("Refusing cleanup without the scratch container ownership label")
    docker("rm", "--force", "--volumes", details["Id"])
    print("Owned scratch database removed.", flush=True)


def main():
    binary = ROOT / "dist" / "mindmax"
    if not binary.is_file():
        raise RuntimeError("Run scripts/build.sh before this smoke test")
    identity = uuid.uuid4().hex
    name = "mindmax-app-smoke-" + identity[:12]
    label = "dev.mindmax.smoke"
    container = None
    server = None
    environment = {key: value for key, value in os.environ.items() if not key.startswith("PG")}
    data_dir = tempfile.TemporaryDirectory(prefix="mindmax-smoke-data-")
    environment["MINDMAX_DATA_DIR"] = data_dir.name
    environment.setdefault("GOCACHE", "/private/tmp/mindmax-go-cache")
    environment.setdefault("GOMODCACHE", "/private/tmp/mindmax-go-modcache")
    password = secrets.token_hex(24)
    try:
        # Docker's automatic host port can change across stop/start. Pin a free
        # port explicitly; if another process wins the bind race, fail and clean up.
        database_port = unused_loopback_port()
        container = docker(
            "run", "--detach", "--pull=never", "--name", name,
            "--label", f"{label}={identity}", "--cpus=2", "--memory=1g",
            "--memory-swap=1g", "--shm-size=128m",
            "--volume", "/var/lib/postgresql/data",
            "--publish", f"127.0.0.1:{database_port}:5432",
            "--env", "POSTGRES_DB=mindmax_smoke",
            "--env", "POSTGRES_USER=mindmax_smoke",
            "--env", f"POSTGRES_PASSWORD={password}", IMAGE,
        )
        details = json.loads(docker("inspect", container))[0]
        binding = details["NetworkSettings"]["Ports"]["5432/tcp"][0]
        if binding["HostIp"] != "127.0.0.1":
            raise RuntimeError("Scratch database must be bound only to loopback")
        database_url = f"postgres://mindmax_smoke:{password}@127.0.0.1:{binding['HostPort']}/mindmax_smoke?sslmode=disable"
        environment["MINDMAX_DATABASE_URL"] = database_url
        environment["MINDMAX_TEST_DATABASE_URL"] = database_url

        def database_started():
            result = subprocess.run(
                [DOCKER, "exec", container, "pg_isready", "-h", "127.0.0.1", "-U", "mindmax_smoke", "-d", "mindmax_smoke"],
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=5,
            )
            return result.returncode == 0

        wait_for(database_started, "scratch database startup")
        tested = subprocess.run(
            [GO, "test", "-race", "-count=1", "./internal/database"],
            cwd=ROOT, env=environment, capture_output=True, text=True, timeout=120,
        )
        if tested.returncode:
            raise RuntimeError("Database integration tests failed; rerun the scoped tests for diagnosis")
        print("Database integration tests passed.", flush=True)
        # Readiness testing starts from an empty database, after test cleanup.
        remaining = docker(
            "exec", container, "psql", "-U", "mindmax_smoke", "-d", "mindmax_smoke", "-Atc",
            "SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'",
        )
        if remaining != "0":
            raise RuntimeError("Integration tests did not leave their scratch database empty")
        port = unused_loopback_port()
        base = f"http://127.0.0.1:{port}"
        environment["MINDMAX_PUBLIC_URL"] = base
        server = subprocess.Popen(
            [str(binary), "serve", "-listen", f"127.0.0.1:{port}"],
            cwd=ROOT, env=environment, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
        )
        wait_for(lambda: check_status(base, "/healthz", 200, "ok"), "HTTP startup")
        if not check_status(base, "/readyz", 503, "unavailable"):
            raise RuntimeError("An unmigrated database must not be ready")
        code, html, headers = response(base, "/")
        if code != 200 or b"Mindmax" not in html or "default-src 'self'" not in headers.get("Content-Security-Policy", ""):
            raise RuntimeError("Built web shell or content security policy is missing")
        scripts = re.findall(rb'<script[^>]+src="([^"]+)"', html)
        if not scripts or any(not path.startswith(b"/assets/") for path in scripts):
            raise RuntimeError("Expected embedded same-origin application script")
        for path in scripts:
            if response(base, path.decode("ascii"))[0] != 200:
                raise RuntimeError("Built application script could not be served")
        for path in ["/api/v1/nonexistent", "/assets/missing.js", "/.git/config"]:
            if response(base, path)[0] != 404:
                raise RuntimeError("Unknown or private path was not rejected")
        for _ in range(2):
            migrated = subprocess.run(
                [str(binary), "migrate"], cwd=ROOT, env=environment,
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30,
            )
            if migrated.returncode:
                raise RuntimeError("Explicit migration command failed")
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "migrated readiness")
        print("Embedded assets and migration readiness passed, including repeat migration.", flush=True)

        docker("stop", "--time=2", container)
        if not check_status(base, "/healthz", 200, "ok") or not check_status(base, "/readyz", 503, "unavailable"):
            raise RuntimeError("Database interruption must affect readiness but not liveness")
        # The owned anonymous volume retains the migrated database across restart.
        docker("start", container)
        wait_for(database_started, "database restart")
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "database reconnection")
        server.send_signal(signal.SIGTERM)
        if server.wait(timeout=15) != 0:
            raise RuntimeError("Server did not shut down cleanly")
        print("Database interruption/reconnection and graceful shutdown passed.", flush=True)
    finally:
        if server is not None and server.poll() is None:
            server.terminate()
            try:
                server.wait(timeout=15)
            except subprocess.TimeoutExpired:
                server.kill()
                server.wait(timeout=5)
        cleanup_container(name, identity)
        data_dir.cleanup()


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, OSError, subprocess.SubprocessError) as error:
        # Timeout exceptions contain command arguments; never print them verbatim.
        message = str(error) if isinstance(error, RuntimeError) else type(error).__name__
        raise SystemExit("Foundation smoke failed: " + message)

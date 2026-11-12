#!/usr/bin/env python3
"""Verify account onboarding against a newly owned disposable database only."""

from concurrent.futures import ThreadPoolExecutor
from http.cookies import SimpleCookie
import json
import os
import secrets
import signal
import subprocess
import threading
import urllib.error
import urllib.request
import uuid

from smoke import (
    ROOT, IMAGE, DOCKER, GO, docker, wait_for, unused_loopback_port,
    cleanup_container, check_status,
)


def require(condition, description):
    if not condition:
        raise RuntimeError(description)


def request(base, path, data=None, cookie=None, origin=True, host=None):
    headers = {}
    if data is not None:
        headers["Content-Type"] = "application/json"
        if origin is not False:
            headers["Origin"] = base if origin is True else origin
    if cookie:
        headers["Cookie"] = cookie
    if host:
        headers["Host"] = host
    req = urllib.request.Request(
        base + path, data=None if data is None else json.dumps(data).encode(),
        headers=headers,
    )
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        result = opener.open(req, timeout=15)
    except urllib.error.HTTPError as error:
        result = error
    with result:
        body = result.read(1 << 20)
        try:
            value = json.loads(body)
        except (ValueError, UnicodeError):
            value = None
        return result.status, value, result.headers


def session_cookie(headers):
    cookies = SimpleCookie()
    for value in headers.get_all("Set-Cookie", []):
        cookies.load(value)
    require(len(cookies) == 1, "Expected exactly one session cookie")
    cookie = next(iter(cookies.values()))
    require(bool(cookie["httponly"]), "Session cookie must be HttpOnly")
    require(cookie["samesite"].lower() == "strict", "Session cookie must use SameSite=Strict")
    require(cookie["path"] == "/", "Session cookie must cover the application")
    require(not cookie["domain"], "Session cookie must be host-only")
    require(not cookie["secure"], "HTTP loopback cookie must be usable locally")
    try:
        age = int(cookie["max-age"])
    except ValueError:
        age = 0
    require(0 < age <= 31 * 24 * 60 * 60, "Session cookie must have a bounded lifetime")
    return cookie.OutputString(attrs=[])


def identity(value):
    require(isinstance(value, dict) and value.get("setupRequired") is False,
            "Configured session must report setup complete")
    user, workspace = value.get("user"), value.get("workspace")
    require(isinstance(user, dict) and bool(user.get("id")), "Session must include a user identity")
    require(user.get("name") == "Smoke Owner" and user.get("email") == "owner@example.invalid",
            "Session must return normalized account details")
    require(isinstance(workspace, dict) and bool(workspace.get("id"))
            and workspace.get("name") == "Smoke Workspace", "Session must include its workspace")
    return value


def anonymous(base, setup_required, cookie=None):
    code, value, _ = request(base, "/api/v1/session", cookie=cookie)
    require(code == 200 and value == {"setupRequired": setup_required, "user": None, "workspace": None},
            "Anonymous session state is incorrect")


def stop(server):
    if server is None or server.poll() is not None:
        return
    server.send_signal(signal.SIGTERM)
    try:
        require(server.wait(timeout=15) == 0, "Account server did not shut down cleanly")
    except subprocess.TimeoutExpired:
        server.kill()
        server.wait(timeout=5)
        raise RuntimeError("Account server shutdown timed out")


def main():
    binary = ROOT / "dist" / "mindmax"
    require(binary.is_file(), "Run scripts/build.sh before this smoke test")
    ownership = uuid.uuid4().hex
    name = "mindmax-auth-smoke-" + ownership[:12]
    server = None
    environment = {key: value for key, value in os.environ.items()
                   if not key.startswith("PG") and not key.startswith("MINDMAX_")}
    password = secrets.token_hex(24)
    account_password = "Scratch-only-" + secrets.token_hex(20)
    port = unused_loopback_port()
    base = f"http://127.0.0.1:{port}"
    environment["MINDMAX_PUBLIC_URL"] = base

    def command(*args):
        return subprocess.run([str(binary), *args], cwd=ROOT, env=environment,
                              capture_output=True, text=True, timeout=30)

    def setup_key():
        result = command("setup-key")
        require(result.returncode == 0, "Scratch setup-key command failed")
        key = result.stdout.strip()
        require(bool(key) and len(key.split()) == 1, "Setup-key must emit only one key")
        return key

    def start():
        process = subprocess.Popen(
            [str(binary), "serve", "-listen", f"127.0.0.1:{port}"],
            cwd=ROOT, env=environment, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
        )
        # Keep a reference before startup checks so a failure still cleans up.
        return process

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
        details = json.loads(docker("inspect", container))[0]
        binding = details["NetworkSettings"]["Ports"]["5432/tcp"][0]
        require(binding["HostIp"] == "127.0.0.1", "Scratch database must bind only to loopback")
        environment["MINDMAX_DATABASE_URL"] = (
            f"postgres://mindmax_smoke:{password}@127.0.0.1:{binding['HostPort']}/mindmax_smoke?sslmode=disable"
        )

        def database_started():
            result = subprocess.run(
                [DOCKER, "exec", container, "pg_isready", "-h", "127.0.0.1", "-U", "mindmax_smoke", "-d", "mindmax_smoke"],
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=5,
            )
            return result.returncode == 0

        wait_for(database_started, "scratch database startup")
        environment["MINDMAX_IDENTITY_TEST_DATABASE_URL"] = environment["MINDMAX_DATABASE_URL"]
        environment.setdefault("GOCACHE", "/private/tmp/mindmax-go-cache")
        environment.setdefault("GOMODCACHE", "/private/tmp/mindmax-go-modcache")
        tested = subprocess.run(
            [GO, "test", "-race", "-count=1", "./internal/identity"],
            cwd=ROOT, env=environment, capture_output=True, text=True, timeout=120,
        )
        require(tested.returncode == 0, "Identity database integration tests failed; rerun scoped tests for diagnosis")
        remaining = docker(
            "exec", container, "psql", "-U", "mindmax_smoke", "-d", "mindmax_smoke", "-Atc",
            "SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'",
        )
        require(remaining == "0", "Identity integration tests must leave their scratch database empty")
        print("Identity database integration tests passed.", flush=True)
        require(command("migrate").returncode == 0, "Scratch account migration failed")
        server = start()
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "scratch account server")
        anonymous(base, True)
        setup = {"setupKey": secrets.token_urlsafe(32), "name": "Smoke Owner",
                 "email": "  OWNER@EXAMPLE.INVALID  ", "password": account_password,
                 "workspaceName": "Smoke Workspace"}
        require(request(base, "/api/v1/setup", {**setup, "setupKey": ""})[0] == 401,
                "Setup must reject a missing operator key")
        require(request(base, "/api/v1/setup", setup)[0] == 401, "Setup must require an operator-generated key")
        first_key = setup_key()
        require(request(base, "/api/v1/setup", setup)[0] == 401, "Setup must reject an incorrect active key")
        setup["setupKey"] = first_key
        docker("exec", container, "psql", "-U", "mindmax_smoke", "-d", "mindmax_smoke", "-v", "ON_ERROR_STOP=1", "-c",
               "UPDATE public.mindmax_installation SET setup_key_expires_at=CURRENT_TIMESTAMP-INTERVAL '1 second'")
        require(request(base, "/api/v1/setup", setup)[0] == 401, "Expired setup key must be rejected")
        rotated_key = setup_key()
        require(first_key != rotated_key, "Setup-key rotation must create a fresh key")
        require(request(base, "/api/v1/setup", setup)[0] == 401, "Rotated setup key must be rejected")
        setup["setupKey"] = rotated_key
        require(request(base, "/api/v1/setup", {**setup, "password": "weak"})[0] == 422,
                "Weak account password must be rejected")
        require(request(base, "/api/v1/setup", setup, origin=False)[0] == 403,
                "Setup must reject a missing Origin")
        require(request(base, "/api/v1/setup", setup, origin="http://untrusted.invalid")[0] == 403,
                "Setup must reject a foreign Origin")
        barrier = threading.Barrier(2)

        def concurrent_setup():
            barrier.wait(timeout=10)
            return request(base, "/api/v1/setup", setup)

        with ThreadPoolExecutor(max_workers=2) as executor:
            attempts = list(executor.map(lambda _: concurrent_setup(), range(2)))
        require(sorted(result[0] for result in attempts) == [201, 409],
                "Concurrent bootstrap must create exactly one account")
        successful = next(result for result in attempts if result[0] == 201)
        expected = identity(successful[1])
        cookie = session_cookie(successful[2])
        require(request(base, "/api/v1/session", cookie=cookie)[:2] == (200, expected),
                "Setup must immediately authenticate the new account")
        anonymous(base, False)
        require(request(base, "/api/v1/setup", setup)[0] == 409, "Repeated bootstrap must be rejected")
        require(command("setup-key").returncode != 0, "Configured install must refuse new setup keys")
        print("Operator-key rotation, password validation and atomic first-account setup passed.", flush=True)

        require(request(base, "/api/v1/logout", {}, cookie=cookie, origin=False)[0] == 403,
                "Logout must reject a missing Origin")
        require(request(base, "/api/v1/logout", {}, cookie=cookie, origin="http://untrusted.invalid")[0] == 403,
                "Logout must reject a foreign Origin")
        require(request(base, "/api/v1/session", cookie=cookie, host="untrusted.invalid")[0] in (400, 403, 421),
                "Session endpoint must reject an untrusted Host")
        require(request(base, "/api/v1/session", cookie=cookie)[:2] == (200, expected),
                "Rejected requests must preserve the valid session")
        require(request(base, "/api/v1/logout", {}, cookie=cookie)[:2] == (200, {"ok": True}),
                "Sign-out must succeed")
        anonymous(base, False, cookie)
        credentials = {"email": "  OWNER@EXAMPLE.INVALID ", "password": account_password}
        require(request(base, "/api/v1/login", {**credentials, "password": "Wrong-scratch-password"})[0] == 401,
                "Sign-in must reject invalid credentials")
        require(request(base, "/api/v1/login", credentials, origin=False)[0] == 403,
                "Sign-in must reject a missing Origin")
        require(request(base, "/api/v1/login", credentials, origin="http://untrusted.invalid")[0] == 403,
                "Sign-in must reject a foreign Origin")
        code, value, headers = request(base, "/api/v1/login", credentials)
        require(code == 200 and identity(value) == expected, "Normalized-email sign-in failed")
        cookie = session_cookie(headers)
        require(request(base, "/api/v1/session", cookie=cookie)[:2] == (200, expected),
                "Refresh must retain account identity")
        stop(server)
        server = start()
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "restarted account server")
        require(request(base, "/api/v1/session", cookie=cookie)[:2] == (200, expected),
                "Account and session must survive a server restart")
        anonymous(base, False)
        docker("exec", container, "psql", "-U", "mindmax_smoke", "-d", "mindmax_smoke", "-v", "ON_ERROR_STOP=1", "-c",
               "UPDATE public.mindmax_sessions SET expires_at=CURRENT_TIMESTAMP-INTERVAL '1 second'")
        anonymous(base, False, cookie)
        code, value, headers = request(base, "/api/v1/login", credentials)
        require(code == 200 and identity(value) == expected, "Expired session must allow a fresh sign-in")
        session_cookie(headers)
        # Run throttling last so its persistent bucket cannot obscure other checks.
        limited = False
        for _ in range(12):
            code, _, headers = request(base, "/api/v1/login", {
                **credentials, "password": "Wrong-scratch-password",
            })
            require(code in (401, 429), "Failed sign-in must reject credentials or throttle")
            if code == 429:
                require(headers.get("Retry-After") is not None, "Throttling must provide a retry interval")
                limited = True
                break
        require(limited, "Repeated failed sign-ins must be rate limited")
        stop(server)
        print("Origin/Host protection, revocation, sign-in, refresh, restart persistence and rate limiting passed.", flush=True)
    finally:
        try:
            stop(server)
        finally:
            cleanup_container(name, ownership)


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, OSError, subprocess.SubprocessError, ValueError, KeyError) as error:
        # Never include request bodies, command arguments or scratch credentials.
        message = str(error) if isinstance(error, RuntimeError) else type(error).__name__
        raise SystemExit("Account smoke failed: " + message)

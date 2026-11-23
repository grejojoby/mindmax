#!/usr/bin/env python3
"""Prove the built image can decode meeting audio, using only resources this script owns.

Runs the image read-only, non-root, with capabilities dropped (as Compose does), against a
disposable PostgreSQL container. A one-second synthetic WAV is uploaded and processed with a
provider address that refuses connections. Getting as far as the provider call means the
server decoded the audio with ffmpeg and encoded the slice; the job then fails with
provider_error. No provider is contacted and nothing outside this script's resources is touched.
"""

import io
import json
import math
import os
import secrets
import struct
import subprocess
import time
import urllib.error
import urllib.request
import uuid
import wave

from auth_smoke import request, require, session_cookie
from smoke import DOCKER, IMAGE as POSTGRES_IMAGE, check_status, cleanup_container, docker, unused_loopback_port, wait_for

LABEL = "dev.mindmax.smoke"


def owned(kind, name, token):
    inspected = subprocess.run([DOCKER, kind, "inspect", name], capture_output=True, text=True, timeout=30)
    if inspected.returncode:
        return None
    details = json.loads(inspected.stdout)[0]
    labels = details.get("Labels") or details.get("Config", {}).get("Labels") or {}
    if labels.get(LABEL) != token:
        raise RuntimeError("Refusing cleanup without the scratch ownership label")
    return details


def tone(seconds=1.0, rate=16000):
    buffer = io.BytesIO()
    with wave.open(buffer, "wb") as out:
        out.setnchannels(1)
        out.setsampwidth(2)
        out.setframerate(rate)
        out.writeframes(b"".join(struct.pack("<h", int(8000 * math.sin(2 * math.pi * 440 * i / rate))) for i in range(int(seconds * rate))))
    return buffer.getvalue()


def put_chunk(base, cookie, meeting, data):
    req = urllib.request.Request(f"{base}/api/v1/meetings/{meeting}/chunks/0/0", data=data, method="PUT",
                                 headers={"Cookie": cookie, "Origin": base, "Content-Type": "application/octet-stream"})
    try:
        result = urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=30)
    except urllib.error.HTTPError as error:
        result = error
    with result:
        return result.status


def main():
    image = os.environ.get("MINDMAX_TEST_IMAGE", "mindmax:local")
    docker("image", "inspect", image)
    token = uuid.uuid4().hex
    network, database, app, volume = (f"mindmax-meetings-{kind}-{token[:12]}" for kind in ("net", "db", "app", "data"))
    password = secrets.token_hex(24)
    port = unused_loopback_port()
    base = f"http://127.0.0.1:{port}"
    url = f"postgres://mindmax:{password}@db:5432/mindmax?sslmode=disable"
    hardening = ["--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--network", network]
    try:
        docker("network", "create", "--label", f"{LABEL}={token}", network)
        docker("volume", "create", "--label", f"{LABEL}={token}", volume)
        docker("run", "--detach", "--pull=never", "--name", database, "--label", f"{LABEL}={token}",
               "--network", network, "--network-alias", "db", "--memory=1g", "--volume", "/var/lib/postgresql/data",
               "--env", "POSTGRES_DB=mindmax", "--env", "POSTGRES_USER=mindmax", "--env", f"POSTGRES_PASSWORD={password}", POSTGRES_IMAGE)
        wait_for(lambda: subprocess.run([DOCKER, "exec", database, "pg_isready", "-h", "127.0.0.1", "-U", "mindmax", "-d", "mindmax"],
                                        capture_output=True, timeout=5).returncode == 0, "scratch database", 60)
        docker("run", "--rm", "--pull=never", "--label", f"{LABEL}={token}", *hardening, "--env", f"MINDMAX_DATABASE_URL={url}", image, "migrate")
        docker("run", "--detach", "--pull=never", "--name", app, "--label", f"{LABEL}={token}", *hardening,
               "--publish", f"127.0.0.1:{port}:9766", "--mount", f"type=volume,source={volume},target=/data",
               "--env", f"MINDMAX_DATABASE_URL={url}", "--env", f"MINDMAX_PUBLIC_URL={base}", "--env", "MINDMAX_DATA_DIR=/data",
               "--env", "MINDMAX_SECRET_KEY=" + __import__("base64").b64encode(secrets.token_bytes(32)).decode(),
               image, "serve", "-listen", "0.0.0.0:9766")
        wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "application readiness", 60)
        details = json.loads(docker("inspect", app))[0]
        require(details["Config"]["User"] == "65532:65532" and details["HostConfig"]["ReadonlyRootfs"], "App must be non-root with a read-only root filesystem")
        version = docker("exec", app, "ffmpeg", "-hide_banner", "-version").splitlines()[0]
        require(version.startswith("ffmpeg version"), "ffmpeg is not present in the image")

        code, _, headers = request(base, "/api/v1/setup", {"name": "Smoke", "email": "meetings@example.invalid",
                                   "password": "Scratch-only-" + secrets.token_hex(20), "workspaceName": "Meetings smoke"})
        require(code == 201, "Scratch account setup failed")
        cookie = session_cookie(headers)
        note = str(uuid.uuid4())
        code, _, _ = request(base, "/api/v1/notes/" + note, {"mutationId": str(uuid.uuid4()), "expectedRevision": 0, "title": "Host", "schemaVersion": 1,
                             "content": {"type": "doc", "content": [{"type": "paragraph", "attrs": {"id": str(uuid.uuid4())}}]}}, cookie=cookie, method="PUT")
        require(code == 200, "Scratch note creation failed")
        code, settings, _ = request(base, "/api/v1/meetings/settings", cookie=cookie)
        require(code == 200 and settings["audioToolAvailable"] is True and settings["encryptionAvailable"] is True, "Server reports no audio decoder or no encryption secret")
        code, settings, _ = request(base, "/api/v1/meetings/settings", {
            "baseUrl": "https://127.0.0.1:9/v1", "transcriptionModel": "openai/gpt-4o-transcribe", "summaryModel": "",
            "language": "auto", "consentAudio": True, "consentText": False, "apiKey": "sk-scratch-" + secrets.token_hex(8)}, cookie=cookie, method="PUT")
        require(code == 200 and settings["keyConfigured"] is True, "Saving scratch settings failed")

        def meeting(source):
            identifier = str(uuid.uuid4())
            code, _, _ = request(base, "/api/v1/meetings", {"id": identifier, "title": "Smoke", "source": source, "noteId": note}, cookie=cookie)
            require(code == 201, "Meeting creation failed")
            return identifier

        good = meeting("upload")
        require(put_chunk(base, cookie, good, tone()) == 200, "Chunk upload failed")
        code, _, _ = request(base, f"/api/v1/meetings/{good}/finalize", {"parts": [{"part": 0, "chunks": 1}]}, cookie=cookie)
        require(code == 200, "Finalize rejected a valid WAV")
        code, _, _ = request(base, f"/api/v1/meetings/{good}/process", {}, cookie=cookie)
        require(code == 202, "Processing was not queued")
        result = {}

        def failed():
            _, value, _ = request(base, f"/api/v1/meetings/{good}", cookie=cookie)
            result.update(value["meeting"])
            return result["status"] == "failed"

        wait_for(failed, "the job to reach the provider call", 60)
        require(result["job"]["errorCode"] == "provider_error",
                "Expected provider_error (audio decoded and encoded) but got " + str(result["job"].get("errorCode")))
        require("sk-scratch" not in json.dumps(result), "The provider key appeared in a response")

        bad = meeting("upload")
        require(put_chunk(base, cookie, bad, b"#EXTM3U\nfile:///etc/passwd\n") == 200, "Chunk upload failed")
        code, _, _ = request(base, f"/api/v1/meetings/{bad}/finalize", {"parts": [{"part": 0, "chunks": 1}]}, cookie=cookie)
        require(code == 422, "A playlist file was accepted as audio")
        print(f"Meetings image passed: {version.split(' Copyright')[0]}, non-root, read-only; a synthetic WAV was decoded and sliced inside the image.", flush=True)
    finally:
        problems = []
        for step in (lambda: cleanup_container(app, token), lambda: cleanup_container(database, token),
                     lambda: owned("network", network, token) and docker("network", "rm", network),
                     lambda: owned("volume", volume, token) and docker("volume", "rm", volume)):
            try:
                step()
            except (RuntimeError, OSError, subprocess.SubprocessError) as error:
                problems.append(type(error).__name__)
        if problems:
            raise RuntimeError("Scratch cleanup incomplete")
        print("Owned scratch resources removed.", flush=True)


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, OSError, subprocess.SubprocessError) as error:
        message = str(error) if isinstance(error, RuntimeError) else type(error).__name__
        raise SystemExit("Meetings smoke failed: " + message)

#!/usr/bin/env python3
"""Verify bundled/external database modes using uniquely owned Docker resources."""

import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile
import uuid
import urllib.error
import urllib.request

from auth_smoke import request, require, session_cookie

from smoke import DOCKER, ROOT, check_status, cleanup_container, docker, unused_loopback_port, wait_for


def compose(project, env_file, files, *args):
    environment = {key: value for key, value in os.environ.items()
                   if not key.startswith(("MINDMAX_", "COMPOSE_", "PG"))}
    command = [DOCKER, "compose", "--project-name", project,
               "--project-directory", str(ROOT), "--env-file", str(env_file)]
    for file in files:
        command.extend(["-f", str(file)])
    result = subprocess.run(command + list(args), cwd=ROOT, env=environment,
                            capture_output=True, text=True, timeout=150)
    if result.returncode:
        # Compose errors/configuration can include connection strings.
        raise RuntimeError(f"Compose {args[0]} failed for the disposable test project")
    return result.stdout.strip()


def write_environment(path, values):
    with path.open("x", encoding="utf-8") as handle:
        os.chmod(path, 0o600)
        for key, value in values.items():
            handle.write(f"{key}={value}\n")


def remove_project(project, env_file, files):
    # Names are generated here, never supplied by a caller. Verify the actual
    # project labels before allowing Compose to remove containers and volumes.
    identifiers = docker("ps", "-aq", "--filter", f"label=com.docker.compose.project={project}").split()
    for identifier in identifiers:
        labels = json.loads(docker("inspect", "--format", "{{json .Config.Labels}}", identifier))
        if labels.get("com.docker.compose.project") != project:
            raise RuntimeError("Scratch project ownership did not match")
    compose(project, env_file, files, "down", "--volumes", "--remove-orphans", "--timeout", "10")


def remove_network(name, identity):
    inspected = subprocess.run([DOCKER, "network", "inspect", name],
                               capture_output=True, text=True, timeout=30)
    if inspected.returncode:
        if "not found" in inspected.stderr or "No such network" in inspected.stderr:
            return
        raise RuntimeError("Could not verify external test network cleanup")
    details = json.loads(inspected.stdout)[0]
    if (details.get("Labels") or {}).get("dev.mindmax.smoke") != identity:
        raise RuntimeError("External test network ownership did not match")
    docker("network", "rm", details["Id"])


def attachment_persistence(project, env_file, files, base, fixture_image):
    app = compose(project, env_file, files, "ps", "-q", "app")
    details = json.loads(docker("inspect", app))[0]
    if details["Config"]["User"] != "65532:65532" or not details["HostConfig"]["ReadonlyRootfs"]:
        raise RuntimeError("Application must run non-root with a read-only root filesystem")
    mounts = [mount for mount in details["Mounts"] if mount["Destination"] == "/data"]
    if len(mounts) != 1 or mounts[0]["Type"] != "volume" or not mounts[0]["RW"]:
        raise RuntimeError("Application must have a writable attachment volume")
    owner = docker("run", "--rm", "--pull=never", "--entrypoint", "stat",
                   "--mount", f"type=volume,source={mounts[0]['Name']},target=/data,readonly",
                   fixture_image, "-c", "%u:%g", "/data")
    if owner != "65532:65532":
        raise RuntimeError("Attachment volume must be owned by the app user")
    code, _, headers = request(base, "/api/v1/setup", {
        "name": "Compose Owner", "email": "compose@example.invalid",
        "password": "Scratch-only-" + secrets.token_hex(20), "workspaceName": "Compose Scratch",
    })
    require(code == 201, "Compose scratch account setup failed")
    cookie = session_cookie(headers)
    note = str(uuid.uuid4())
    payload = {"mutationId": str(uuid.uuid4()), "expectedRevision": 0,
               "title": "Compose attachment", "schemaVersion": 1,
               "content": {"type": "doc", "content": [{"type": "paragraph", "attrs": {"id": str(uuid.uuid4())}}]}}
    require(request(base, "/api/v1/notes/" + note, payload, cookie=cookie, method="PUT")[0] == 200,
            "Compose scratch note creation failed")
    path = "/api/v1/attachments/" + str(uuid.uuid4())
    content = "name,value\nहिंदी,1\n".encode()

    def transfer(method, body=None):
        headers = {"Cookie": cookie, "Origin": base}
        if body is not None:
            headers.update({"Content-Type": "application/octet-stream", "X-Filename": "sample.csv"})
        url = base + path + ("?noteId=" + note if method == "PUT" else "")
        req = urllib.request.Request(url, data=body, headers=headers, method=method)
        try:
            response = urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=30)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            return response.status, response.read()

    require(transfer("PUT", content)[0] == 200, "Compose attachment upload failed")
    require(transfer("GET") == (200, content), "Compose attachment download failed")
    compose(project, env_file, files, "up", "-d", "--no-build", "--no-deps", "--force-recreate", "--wait", "--wait-timeout", "90", "app")
    require(transfer("GET") == (200, content), "Attachment bytes did not survive app recreation")


def main():
    image = os.environ.get("MINDMAX_TEST_IMAGE", "mindmax:local")
    docker("image", "inspect", image)
    token = uuid.uuid4().hex
    bundled_project = "mindmax-compose-test-" + token
    external_project = "mindmax-external-test-" + token
    external_container = "mindmax-external-db-" + token
    external_network = "mindmax-external-net-" + token
    bundled_files = [ROOT / "compose.yaml", ROOT / "compose.postgres.yaml"]
    with tempfile.TemporaryDirectory(prefix="mindmax-compose-test-") as directory:
        directory = Path(directory)
        bundled_env = directory / "bundled.env"
        bundled_port = unused_loopback_port()
        write_environment(bundled_env, {
            "MINDMAX_IMAGE": image, "MINDMAX_HTTP_PORT": bundled_port,
            "MINDMAX_BIND_ADDRESS": "127.0.0.1",
            "MINDMAX_PUBLIC_URL": f"http://127.0.0.1:{bundled_port}",
            "MINDMAX_POSTGRES_PASSWORD": secrets.token_hex(32),
            "MINDMAX_POSTGRES_ADMIN_PASSWORD": secrets.token_hex(32),
        })
        try:
            compose(bundled_project, bundled_env, bundled_files, "config", "--quiet")
            compose(bundled_project, bundled_env, bundled_files, "up", "-d", "--no-build", "--wait", "--wait-timeout", "90")
            base = f"http://127.0.0.1:{bundled_port}"
            if not check_status(base, "/readyz", 200, "ready"):
                raise RuntimeError("Bundled application did not become ready")
            app = compose(bundled_project, bundled_env, bundled_files, "ps", "-q", "app")
            details = json.loads(docker("inspect", app))[0]
            if details["Config"]["User"] != "65532:65532" or not details["HostConfig"]["ReadonlyRootfs"]:
                raise RuntimeError("Application must run non-root with a read-only root filesystem")
            if "ALL" not in details["HostConfig"]["CapDrop"]:
                raise RuntimeError("Application capabilities were not dropped")

            def sql(statement):
                return compose(bundled_project, bundled_env, bundled_files, "exec", "-T", "postgres",
                               "psql", "-U", "postgres", "-d", "mindmax", "-Atc", statement)

            if sql("SELECT rolsuper,rolcreatedb,rolcreaterole FROM pg_roles WHERE rolname='mindmax'") != "f|f|f":
                raise RuntimeError("Bundled application database role is overprivileged")
            compose(bundled_project, bundled_env, bundled_files, "stop", "postgres")
            if not check_status(base, "/healthz", 200, "ok") or not check_status(base, "/readyz", 503, "unavailable"):
                raise RuntimeError("Database downtime must affect readiness, not liveness")
            compose(bundled_project, bundled_env, bundled_files, "start", "postgres")
            wait_for(lambda: check_status(base, "/readyz", 200, "ready"), "bundled database reconnection")
            sql(f"INSERT INTO public.mindmax_metadata VALUES ('compose-smoke', '{token}')")
            compose(bundled_project, bundled_env, bundled_files, "down", "--timeout", "10")
            compose(bundled_project, bundled_env, bundled_files, "up", "-d", "--no-build", "--wait", "--wait-timeout", "90")
            if sql("SELECT value FROM public.mindmax_metadata WHERE key='compose-smoke'") != token:
                raise RuntimeError("Bundled database data did not survive container recreation")
            if not check_status(base, "/readyz", 200, "ready"):
                raise RuntimeError("Recreated application did not become ready")
            # Discover the pinned database image from the verified Compose model.
            model = json.loads(compose(bundled_project, bundled_env, bundled_files, "config", "--format", "json"))
            postgres_image = model["services"]["postgres"]["image"]
            attachment_persistence(bundled_project, bundled_env, bundled_files, base, postgres_image)
            print("Bundled mode passed: non-root app, restricted DB role, migrations, and persisted data.", flush=True)
        finally:
            remove_project(bundled_project, bundled_env, bundled_files)

        external_env = directory / "external.env"
        external_override = directory / "external-network.yaml"
        external_override.write_text(f"networks:\n  default:\n    external: true\n    name: {external_network}\n")
        external_files = [ROOT / "compose.yaml", external_override]
        external_port = unused_loopback_port()
        password = secrets.token_hex(32)
        write_environment(external_env, {
            "MINDMAX_IMAGE": image, "MINDMAX_HTTP_PORT": external_port,
            "MINDMAX_BIND_ADDRESS": "127.0.0.1",
            "MINDMAX_PUBLIC_URL": f"http://127.0.0.1:{external_port}",
            "MINDMAX_DATABASE_URL": f"postgresql://mindmax:{password}@external-db:5432/mindmax?sslmode=disable",
        })
        try:
            docker("network", "create", "--label", "dev.mindmax.smoke=" + token, external_network)
            docker("run", "--detach", "--pull=never", "--name", external_container,
                   "--label", "dev.mindmax.smoke=" + token,
                   "--network", external_network, "--network-alias", "external-db",
                   "--memory=1g", "--volume", "/var/lib/postgresql/data",
                   "--mount", f"type=bind,source={ROOT / 'packaging/docker/init-app-db.sh'},target=/docker-entrypoint-initdb.d/10-mindmax.sh,readonly",
                   "--env", "POSTGRES_USER=postgres", "--env", "POSTGRES_DB=postgres",
                   "--env", "MINDMAX_POSTGRES_PASSWORD=" + password,
                   "--env", "POSTGRES_PASSWORD=" + secrets.token_hex(32), postgres_image)

            def database_ready():
                result = subprocess.run([DOCKER, "exec", external_container, "pg_isready", "-h", "127.0.0.1",
                                         "-U", "postgres", "-d", "postgres"],
                                        capture_output=True, timeout=5)
                return result.returncode == 0

            wait_for(database_ready, "external fixture database")
            services = compose(external_project, external_env, external_files, "config", "--services").splitlines()
            if sorted(services) != ["app", "migrate"]:
                raise RuntimeError("External mode unexpectedly contains a database service")
            invalid_env = directory / "invalid.env"
            write_environment(invalid_env, {
                "MINDMAX_IMAGE": image, "MINDMAX_HTTP_PORT": external_port,
                "MINDMAX_DATABASE_URL": "",
            })
            try:
                compose(external_project, invalid_env, external_files, "up", "-d", "--no-build", "--wait", "--wait-timeout", "30")
            except RuntimeError:
                migration_id = compose(external_project, invalid_env, external_files, "ps", "-aq", "migrate")
                state = json.loads(docker("inspect", "--format", "{{json .State}}", migration_id))
                if state["Status"] != "exited" or state["ExitCode"] != 1:
                    raise RuntimeError("Missing database URL did not fail the migration as expected")
                app_id = compose(external_project, invalid_env, external_files, "ps", "-aq", "app")
                if app_id and json.loads(docker("inspect", "--format", "{{json .State.Running}}", app_id)):
                    raise RuntimeError("Application started despite failed migration")
            else:
                raise RuntimeError("Missing external database URL was accepted")
            compose(external_project, invalid_env, external_files, "down", "--timeout", "10")
            compose(external_project, external_env, external_files, "up", "-d", "--no-build", "--wait", "--wait-timeout", "90")
            if not check_status(f"http://127.0.0.1:{external_port}", "/readyz", 200, "ready"):
                raise RuntimeError("External-database application did not become ready")
            attachment_persistence(external_project, external_env, external_files,
                                   f"http://127.0.0.1:{external_port}", postgres_image)
            compose(external_project, external_env, external_files, "down", "--timeout", "10")
            if not database_ready():
                raise RuntimeError("Stopping the app affected the external database")
            if docker("exec", external_container, "psql", "-U", "postgres", "-d", "mindmax", "-Atc",
                      "SELECT count(*) FROM public.mindmax_schema_migrations") != str(len(list((ROOT / "db" / "migrations").glob("*.sql")))):
                raise RuntimeError("External database migration state was not preserved")
            print("External mode passed: app and migration only; existing database survives app shutdown.", flush=True)
        finally:
            try:
                remove_project(external_project, external_env, external_files)
            finally:
                try:
                    cleanup_container(external_container, token)
                finally:
                    remove_network(external_network, token)
        print("Owned Compose test containers, networks and volumes removed.", flush=True)


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, OSError, subprocess.SubprocessError) as error:
        message = str(error) if isinstance(error, RuntimeError) else type(error).__name__
        raise SystemExit("Compose smoke failed: " + message)

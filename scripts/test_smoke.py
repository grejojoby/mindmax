"""Check scratch-resource cleanup without starting Docker or the application."""

import contextlib
import io
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest import mock
import uuid

from scripts import smoke


class CleanupTests(unittest.TestCase):
    identity = "bc7f6b3b8c2f4c7ea5dc681ec92b7841"
    name = "mindmax-app-smoke-" + identity[:12]
    container_id = "c" * 64

    def inspected(self, labels=None):
        if labels is None:
            labels = {"dev.mindmax.smoke": self.identity}
        return subprocess.CompletedProcess(
            [], 0, json.dumps([{"Id": self.container_id, "Config": {"Labels": labels}}]), ""
        )

    def test_owned_container_removed_by_id_with_volumes(self):
        with mock.patch.object(smoke.subprocess, "run", return_value=self.inspected()) as run:
            with mock.patch.object(smoke, "docker") as docker, contextlib.redirect_stdout(io.StringIO()):
                smoke.cleanup_container(self.name, self.identity)
        self.assertEqual(run.call_args.args[0], [smoke.DOCKER, "inspect", self.name])
        docker.assert_called_once_with("rm", "--force", "--volumes", self.container_id)

    def test_full_ownership_identity_required(self):
        for labels in ({}, {"dev.mindmax.smoke": self.identity[:12]}, {"dev.mindmax.smoke": "other"}):
            with self.subTest(labels=labels):
                with mock.patch.object(smoke.subprocess, "run", return_value=self.inspected(labels)):
                    with mock.patch.object(smoke, "docker") as docker:
                        with self.assertRaisesRegex(RuntimeError, "ownership label"):
                            smoke.cleanup_container(self.name, self.identity)
                docker.assert_not_called()

    def test_absent_container_needs_no_removal(self):
        for message in ("Error: No such object: scratch", "Error: No such container: scratch"):
            with self.subTest(message=message):
                result = subprocess.CompletedProcess([], 1, "", message)
                with mock.patch.object(smoke.subprocess, "run", return_value=result):
                    with mock.patch.object(smoke, "docker") as docker:
                        smoke.cleanup_container(self.name, self.identity)
                docker.assert_not_called()

    def test_inspect_failure_does_not_authorize_removal(self):
        result = subprocess.CompletedProcess([], 1, "", "Cannot connect to Docker daemon")
        with mock.patch.object(smoke.subprocess, "run", return_value=result):
            with mock.patch.object(smoke, "docker") as docker:
                with self.assertRaisesRegex(RuntimeError, "Could not verify"):
                    smoke.cleanup_container(self.name, self.identity)
        docker.assert_not_called()

    @mock.patch.object(smoke, "unused_loopback_port", return_value=54321)
    def test_partial_run_failure_still_removes_owned_container(self, _port):
        failures = (
            RuntimeError("Docker run failed"),
            subprocess.TimeoutExpired(["docker", "run", "synthetic-private-argument"], 60),
        )
        for failure in failures:
            with self.subTest(failure=type(failure).__name__), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                (root / "dist").mkdir()
                (root / "dist" / "mindmax").touch()
                with mock.patch.object(smoke, "ROOT", root):
                    with mock.patch.object(smoke.uuid, "uuid4", return_value=uuid.UUID(hex=self.identity)):
                        with mock.patch.object(smoke, "docker", side_effect=[failure, ""]) as docker:
                            with mock.patch.object(smoke.subprocess, "run", return_value=self.inspected()) as run:
                                with contextlib.redirect_stdout(io.StringIO()):
                                    with self.assertRaises(type(failure)):
                                        smoke.main()
                self.assertEqual(docker.call_args_list[0].args[0], "run")
                run_args = docker.call_args_list[0].args
                self.assertRegex(run_args[run_args.index("--publish") + 1], r"^127\.0\.0\.1:[1-9][0-9]*:5432$")
                self.assertEqual(docker.call_args_list[1].args, ("rm", "--force", "--volumes", self.container_id))
                self.assertEqual(run.call_args.args[0], [smoke.DOCKER, "inspect", self.name])

    @mock.patch.object(smoke, "unused_loopback_port", return_value=54321)
    def test_failure_after_id_return_still_removes_owned_container(self, _port):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "dist").mkdir()
            (root / "dist" / "mindmax").touch()
            with mock.patch.object(smoke, "ROOT", root):
                with mock.patch.object(smoke.uuid, "uuid4", return_value=uuid.UUID(hex=self.identity)):
                    with mock.patch.object(smoke, "docker", side_effect=[self.container_id, RuntimeError("Docker inspect failed"), ""]) as docker:
                        with mock.patch.object(smoke.subprocess, "run", return_value=self.inspected()):
                            with contextlib.redirect_stdout(io.StringIO()):
                                with self.assertRaisesRegex(RuntimeError, "Docker inspect failed"):
                                    smoke.main()
            self.assertEqual(docker.call_args_list[-1].args, ("rm", "--force", "--volumes", self.container_id))

    def test_docker_failure_redacts_arguments_and_output(self):
        secret = "synthetic-private-argument"
        result = subprocess.CompletedProcess([], 1, secret, secret)
        with mock.patch.object(smoke.subprocess, "run", return_value=result):
            with self.assertRaises(RuntimeError) as raised:
                smoke.docker("run", "--env", "POSTGRES_PASSWORD=" + secret)
        self.assertEqual(str(raised.exception), "Docker run failed")
        self.assertNotIn(secret, str(raised.exception))


if __name__ == "__main__":
    unittest.main()

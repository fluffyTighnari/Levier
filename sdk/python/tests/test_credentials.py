from __future__ import annotations

import os
import stat
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from levier_app.credentials import (
    Credentials,
    CredentialsError,
    Secret,
    default_credentials_path,
    load_credentials,
    resolve_server,
    save_credentials,
)


class CredentialsTest(unittest.TestCase):
    def test_round_trip_canonical_file(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "app.json"
            save_credentials(path, Credentials(
                app_id="app-1",
                app_name="demo",
                api_key=Secret("mw_secret"),
                server="http://127.0.0.1:3520/",
            ))
            loaded = load_credentials(path)
            if os.name != "nt":
                self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o600)
            self.assertEqual(loaded.app_id, "app-1")
            self.assertEqual(loaded.api_key.reveal(), "mw_secret")
            self.assertEqual(loaded.server, "http://127.0.0.1:3520")
            self.assertNotIn("mw_secret", repr(loaded))

    def test_legacy_file_still_loads(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "app.json"
            path.write_text(
                '{"app_id":"a","app_name":"n","api_key":"mw_x"}',
                encoding="utf-8",
            )
            os.chmod(path, 0o600)
            loaded = load_credentials(path)
            self.assertEqual(loaded.app_id, "a")
            self.assertEqual(loaded.credential_version, 1)
            self.assertEqual(loaded.server, "")

    def test_uses_global_profile_for_path_and_server(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            home = Path(directory)
            (home / "config.yaml").write_text(
                "server: http://levier.internal:3520\n"
                f"credentials: {home / 'credentials' / 'demo.json'}\n",
                encoding="utf-8",
            )
            with mock.patch.dict(os.environ, {"LEVIER_HOME": directory}, clear=True):
                self.assertEqual(
                    default_credentials_path("demo"),
                    home / "credentials" / "demo.json",
                )
                credentials = Credentials(
                    app_id="app-1",
                    app_name="demo",
                    api_key=Secret("mw_secret"),
                    server="http://stale.test:3520",
                )
                self.assertEqual(
                    resolve_server(credentials),
                    "http://levier.internal:3520",
                )

    def test_stat_permission_error_is_credentials_error(self) -> None:
        with mock.patch.object(Path, "stat", side_effect=PermissionError("denied")):
            with self.assertRaises(CredentialsError):
                load_credentials("/protected/credentials.json")

    @unittest.skipIf(os.name == "nt", "POSIX mode bits are not enforced on Windows")
    def test_rejects_loose_permissions(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "app.json"
            path.write_text(
                '{"app_id":"a","app_name":"n","api_key":"mw_x"}',
                encoding="utf-8",
            )
            os.chmod(path, 0o644)
            with self.assertRaises(CredentialsError):
                load_credentials(path)

    def test_rejects_invalid_utf8_and_boolean_credential_version(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "app.json"
            path.write_bytes(b"\xff\xfe\x00")
            if os.name != "nt":
                os.chmod(path, 0o600)
            with self.assertRaises(CredentialsError) as raised:
                load_credentials(path)
            self.assertIn("read credentials", str(raised.exception))

            path.write_text(
                '{"app_id":"a","app_name":"n","api_key":"mw_x","credential_version":true}',
                encoding="utf-8",
            )
            if os.name != "nt":
                os.chmod(path, 0o600)
            with self.assertRaises(CredentialsError):
                load_credentials(path)


if __name__ == "__main__":
    unittest.main()

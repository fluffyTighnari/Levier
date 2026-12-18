"""Tests for the one-import App wrapper."""

from __future__ import annotations

import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from levier import App


class AppWrapperTest(unittest.TestCase):
    def credentials(self) -> Path:
        directory = Path(tempfile.mkdtemp())
        path = directory / "app.json"
        path.write_text(
            json.dumps(
                {
                    "credential_version": 1,
                    "app_id": "app-1",
                    "app_name": "demo",
                    "api_key": "mw_test",
                    "server": "http://127.0.0.1:3520",
                }
            ),
            encoding="utf-8",
        )
        if os.name != "nt":
            path.chmod(0o600)
        return path

    def test_tools_and_runtime_defaults(self) -> None:
        path = self.credentials()
        app = App(
            tools=[],
            credentials=str(path),
            runtime="echo1",
        )

        @app.tool
        def counter_add(delta: int) -> dict:
            """Add delta."""
            return {"value": delta}

        self.assertEqual(app.runtime, "echo1")
        manifest = app._app.tools_manifest()
        self.assertEqual(manifest[0]["name"], "counter_add")
        self.assertEqual(manifest[0]["schema"]["properties"]["delta"], {"type": "integer"})

    def test_start_and_close_background_connection(self) -> None:
        path = self.credentials()
        app = App(tools=[], credentials=str(path), runtime="echo1")
        with patch.object(app._app, "run", return_value=0) as run, patch.object(
            app._app, "wait_connected", return_value=True
        ) as wait, patch.object(app._app, "stop") as stop:
            app.start(timeout=4.0)
            wait.assert_called_once_with(timeout=4.0)
            app.close()
            stop.assert_called_once()
            run.assert_called_once_with(handle_signals=False)


if __name__ == "__main__":
    unittest.main()

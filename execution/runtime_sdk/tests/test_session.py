"""Session storage tests.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from levier_runtime.session import (
    FileSessionStore,
    MemorySessionStore,
    SessionHandle,
    SessionStateError,
    SessionUnavailableError,
    decode_state,
    describe,
    encode_state,
    from_config,
)


class MemoryStoreTest(unittest.IsolatedAsyncioTestCase):
    async def test_round_trip(self) -> None:
        store = MemorySessionStore()
        self.assertIsNone(await store.load("s-1"))
        await store.save("s-1", b"first")
        await store.save("s-1", b"second")
        self.assertEqual(await store.load("s-1"), b"second")
        await store.delete("s-1")
        self.assertIsNone(await store.load("s-1"))

    async def test_empty_id_is_rejected(self) -> None:
        with self.assertRaises(ValueError):
            await MemorySessionStore().load("  ")


class FileStoreTest(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self) -> None:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.directory = Path(directory.name)
        self.store = FileSessionStore(self.directory)

    async def test_round_trip_survives_a_new_store_instance(self) -> None:
        await self.store.save("s-1", b'{"messages":[]}')
        # A restart is a new instance pointing at the same directory.
        reopened = FileSessionStore(self.directory)
        self.assertEqual(await reopened.load("s-1"), b'{"messages":[]}')

    async def test_missing_session_is_none(self) -> None:
        self.assertIsNone(await self.store.load("s-missing"))

    async def test_unsafe_id_cannot_escape_the_directory(self) -> None:
        with self.assertRaises(ValueError):
            await self.store.load("../../etc/passwd")

    async def test_delete_is_idempotent(self) -> None:
        await self.store.save("s-1", b"x")
        await self.store.delete("s-1")
        await self.store.delete("s-1")
        self.assertIsNone(await self.store.load("s-1"))

    async def test_write_is_atomic(self) -> None:
        await self.store.save("s-1", b"state")
        leftovers = list(self.directory.glob("*.tmp"))
        self.assertEqual(leftovers, [])


class ConfigTest(unittest.TestCase):
    def test_from_config(self) -> None:
        self.assertIsNone(from_config("none", ""))
        self.assertIsNone(from_config("", ""))
        self.assertIsInstance(from_config("memory", ""), MemorySessionStore)
        with tempfile.TemporaryDirectory() as directory:
            store = from_config("file", directory)
            self.assertIsInstance(store, FileSessionStore)

    def test_file_store_needs_a_path(self) -> None:
        with self.assertRaises(ValueError) as raised:
            from_config("file", "")
        self.assertEqual(getattr(raised.exception, "code", ""), "CONFIG_ERROR")

    def test_unknown_store_is_rejected(self) -> None:
        with self.assertRaises(ValueError) as raised:
            from_config("redis", "")
        self.assertEqual(getattr(raised.exception, "code", ""), "CONFIG_ERROR")

    def test_describe(self) -> None:
        self.assertEqual(describe(None), {"store": "none"})
        self.assertEqual(describe(MemorySessionStore()), {"store": "memory"})

    def test_state_helpers(self) -> None:
        raw = encode_state({"step": 3})
        self.assertEqual(decode_state(raw), {"step": 3})
        with self.assertRaises(ValueError):
            decode_state(b"[]")
        with self.assertRaises(ValueError):
            decode_state(b'{"step":NaN}')
        with self.assertRaises(ValueError):
            encode_state({"step": float("inf")})


class CrossProcessTest(unittest.TestCase):
    """The store's location is external, so a new process continues the session.

    A sandbox is disposable: the container stops, and a fresh process — possibly a
    new container mounting the same volume — has to pick the conversation back up.
    Nothing survives except the directory the environment pointed it at.
    """

    def test_state_survives_a_process_swap_through_the_env_path(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            sessions = root / "sessions"
            config_path = root / "runtime.yaml"
            config_path.write_text(
                'middleware:\n'
                '  address: "127.0.0.1:3522"\n'
                '  auth_token: "token"\n'
                'runtime:\n'
                '  name: "react1"\n'
                '  instance_id: "react-local-1"\n',
                encoding="utf-8",
            )

            src = str(Path(__file__).resolve().parents[1] / "src")
            env = dict(os.environ)
            env["LEVIER_RUNTIME_CONFIG"] = str(config_path)
            env["LEVIER_SESSION_STORE"] = "file"
            env["LEVIER_SESSION_PATH"] = str(sessions)
            env["PYTHONPATH"] = (
                src + os.pathsep + env["PYTHONPATH"] if env.get("PYTHONPATH") else src
            )

            save = (
                "import asyncio, os\n"
                "from levier_runtime.config import load_runtime_config\n"
                "from levier_runtime.session import from_config\n"
                "cfg = load_runtime_config(os.environ['LEVIER_RUNTIME_CONFIG'])\n"
                "store = from_config(cfg.session_store, cfg.session_path)\n"
                "asyncio.run(store.save('session-1', b'round-one'))\n"
            )
            # This process exits (the sandbox goes away) after writing one round.
            subprocess.run([sys.executable, "-c", save], env=env, check=True)

            load = (
                "import asyncio, os, sys\n"
                "from levier_runtime.config import load_runtime_config\n"
                "from levier_runtime.session import from_config\n"
                "cfg = load_runtime_config(os.environ['LEVIER_RUNTIME_CONFIG'])\n"
                "store = from_config(cfg.session_store, cfg.session_path)\n"
                "state = asyncio.run(store.load('session-1'))\n"
                "sys.exit(0 if state == b'round-one' else 1)\n"
            )
            # A different process, same external path, still sees round one.
            subprocess.run([sys.executable, "-c", load], env=env, check=True)

            self.assertTrue((sessions / "session-1.session").exists())


if __name__ == "__main__":
    unittest.main()


class SessionHandleTest(unittest.IsolatedAsyncioTestCase):
    async def test_file_store_round_trip_and_default_copy(self) -> None:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        store = FileSessionStore(Path(directory.name))
        handle = SessionHandle(store, "session-1")
        self.assertTrue(handle.available)
        default = {"messages": []}
        state = await handle.load(default=default)
        state["messages"].append({"role": "user", "content": "hi"})
        self.assertEqual(default, {"messages": []})
        await handle.save(state)

        reopened = SessionHandle(FileSessionStore(Path(directory.name)), "session-1")
        self.assertEqual(
            await reopened.load(),
            {"messages": [{"role": "user", "content": "hi"}]},
        )
        self.assertEqual(
            (Path(directory.name) / "session-1.session").read_bytes(),
            encode_state({"messages": [{"role": "user", "content": "hi"}]}),
        )

    async def test_edit_saves_only_on_clean_exit(self) -> None:
        store = MemorySessionStore()
        handle = SessionHandle(store, "session-1")
        async with handle.edit(default={"n": 0}) as state:
            state["n"] = 1
        self.assertEqual(await handle.load(), {"n": 1})
        with self.assertRaises(RuntimeError):
            async with handle.edit() as state:
                state["n"] = 2
                raise RuntimeError("stop")
        self.assertEqual(await handle.load(), {"n": 1})

    async def test_raw_helpers_and_delete(self) -> None:
        store = MemorySessionStore()
        handle = SessionHandle(store, "session-1")
        await handle.save_raw(b"raw")
        self.assertEqual(await handle.load_raw(), b"raw")
        await handle.delete()
        self.assertIsNone(await handle.load_raw())

    async def test_rejects_non_finite_json_and_bad_defaults(self) -> None:
        store = MemorySessionStore()
        handle = SessionHandle(store, "session-1")
        with self.assertRaises(SessionStateError):
            await handle.save({"bad": float("nan")})
        self.assertIsNone(await store.load("session-1"))
        await store.save("session-1", b'{"bad":NaN}')
        with self.assertRaises(SessionStateError):
            await handle.load()
        await store.delete("session-1")
        with self.assertRaises(SessionStateError):
            await handle.load(default={"bad": object()})

    async def test_unavailable_messages_point_to_configuration(self) -> None:
        with self.assertRaises(SessionUnavailableError) as raised:
            await SessionHandle(None, "session-1").load()
        self.assertIn("runtime.session.store", str(raised.exception))
        with self.assertRaises(SessionUnavailableError) as raised:
            await SessionHandle(MemorySessionStore(), "").load()
        self.assertIn("session_id", str(raised.exception))


class RuntimeSessionStoreTest(unittest.TestCase):
    def test_runtime_builds_store_from_config_and_explicit_store_wins(self) -> None:
        from levier_runtime import Runtime
        from levier_runtime.config import MiddlewareConfig, RuntimeConfig

        with tempfile.TemporaryDirectory() as directory:
            config = RuntimeConfig(
                runtime_name="demo",
                instance_id="demo-1",
                middleware=MiddlewareConfig(address="127.0.0.1:3522", auth_token="token"),
                session_store="file",
                session_path=directory,
            )
            runtime = Runtime(config)
            store = runtime.session_store()
            self.assertIsInstance(store, FileSessionStore)
            self.assertIs(runtime.session_store(), store)

            explicit = MemorySessionStore()
            override = Runtime(config, session_store=explicit)
            self.assertIs(override.session_store(), explicit)

        none = Runtime(
            RuntimeConfig(
                runtime_name="demo",
                instance_id="demo-1",
                middleware=MiddlewareConfig(address="127.0.0.1:3522", auth_token="token"),
            )
        )
        self.assertIsNone(none.session_store())

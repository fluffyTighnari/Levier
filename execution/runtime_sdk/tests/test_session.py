"""Session storage tests.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import tempfile
import unittest
from pathlib import Path

from levier_runtime.session import (
    FileSessionStore,
    MemorySessionStore,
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
        with self.assertRaises(ValueError):
            from_config("file", "")

    def test_unknown_store_is_rejected(self) -> None:
        with self.assertRaises(ValueError):
            from_config("redis", "")

    def test_describe(self) -> None:
        self.assertEqual(describe(None), {"store": "none"})
        self.assertEqual(describe(MemorySessionStore()), {"store": "memory"})

    def test_state_helpers(self) -> None:
        raw = encode_state({"step": 3})
        self.assertEqual(decode_state(raw), {"step": 3})
        with self.assertRaises(ValueError):
            decode_state(b"[]")


if __name__ == "__main__":
    unittest.main()

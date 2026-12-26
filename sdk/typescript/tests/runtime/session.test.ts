import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import os from "node:os";
import path from "node:path";

import { afterAll, describe, expect, it } from "vitest";

import {
  ConfigError,
  FileSessionStore,
  MemorySessionStore,
  SessionHandle,
  SessionStateError,
  SessionUnavailableError,
  decodeState,
  encodeState,
  fromConfig,
  from_config,
} from "levier-runtime";

const dirs: string[] = [];
function tempDir(): string {
  const dir = mkdtempSync(path.join(os.tmpdir(), "levier-ts-session-"));
  dirs.push(dir);
  return dir;
}
afterAll(() => {
  for (const dir of dirs) rmSync(dir, { recursive: true, force: true });
});

describe("Session stores", () => {
  it("supports memory lifecycle and isolates byte copies", async () => {
    const store = new MemorySessionStore();
    expect(await store.load("s1")).toBeNull();
    const bytes = Uint8Array.from([1, 2, 3]);
    await store.save(" s1 ", bytes);
    bytes[0] = 9;
    expect(Array.from((await store.load("s1"))!)).toEqual([1, 2, 3]);
    expect(store.size).toBe(1);
    await store.delete("s1");
    expect(await store.load("s1")).toBeNull();
    await expect(store.load("  ")).rejects.toThrow(/session_id is required/);
  });

  it("supports atomic file store, deletion and path traversal rejection", async () => {
    const dir = tempDir();
    const store = new FileSessionStore(dir);
    expect(await store.load("s1")).toBeNull();
    await store.save("s1", Uint8Array.from([10, 20]));
    const file = path.join(dir, "s1.session");
    expect(existsSync(file)).toBe(true);
    expect(Array.from(readFileSync(file))).toEqual([10, 20]);
    expect(existsSync(path.join(dir, "s1.session.tmp"))).toBe(false);
    await store.save("s1", Uint8Array.from([30]));
    expect(Array.from((await store.load("s1"))!)).toEqual([30]);
    await store.delete("s1");
    expect(await store.load("s1")).toBeNull();
    await store.delete("s1");

    for (const bad of ["../x", "a/b", "a\\b", ".", "..", " "]) {
      await expect(store.save(bad, Uint8Array.from([1]))).rejects.toThrow();
    }
  });

  it("handles concurrent file saves atomically and surfaces write/read failures", async () => {
    const dir = tempDir();
    const store = new FileSessionStore(dir);
    const payloads = Array.from({ length: 8 }, (_, index) =>
      new TextEncoder().encode(`{"value":${index}}`),
    );
    await Promise.all(payloads.map((payload) => store.save("s1", payload)));
    const loaded = await store.load("s1");
    expect(loaded).not.toBeNull();
    const decoded = JSON.parse(new TextDecoder().decode(loaded!)) as { value: number };
    expect(decoded.value).toBeGreaterThanOrEqual(0);
    expect(decoded.value).toBeLessThan(8);
    expect(readdirSync(dir)).toEqual(["s1.session"]);

    const missing = path.join(dir, "missing");
    const missingStore = new FileSessionStore(missing);
    rmSync(missing, { recursive: true, force: true });
    await expect(missingStore.save("s1", Uint8Array.from([1]))).rejects.toThrow();

    mkdirSync(path.join(dir, "readerr.session"));
    await expect(store.load("readerr")).rejects.toThrow();
    expect(readdirSync(dir).filter((name) => name.endsWith(".tmp"))).toEqual([]);
  });

  it("builds stores from config and rejects invalid store/path", () => {
    expect(fromConfig("", "")).toBeNull();
    expect(fromConfig("none", "")).toBeNull();
    expect(fromConfig("memory", "")).toBeInstanceOf(MemorySessionStore);
    expect(fromConfig(" FILE ", tempDir())).toBeInstanceOf(FileSessionStore);
    expect(() => fromConfig("file", "")).toThrow(ConfigError);
    expect(() => fromConfig("weird", "")).toThrow(ConfigError);
    expect(from_config("memory", "")).toBeInstanceOf(MemorySessionStore);
  });

  it("encodes and decodes strict JSON state", () => {
    expect(Array.from(encodeState({ a: 1 }))).toEqual(Array.from(new TextEncoder().encode('{"a":1}')));
    expect(decodeState(new TextEncoder().encode('{"a":1}'))).toEqual({ a: 1 });
    for (const bad of [
      new Uint8Array([0xff, 0xfe]),
      new TextEncoder().encode("{bad"),
      new TextEncoder().encode("[1,2]"),
      new TextEncoder().encode("null"),
    ]) {
      expect(() => decodeState(bad)).toThrow(SessionStateError);
    }
    expect(() => encodeState({ bad: Number.NaN })).toThrow(SessionStateError);
  });
});

describe("SessionHandle", () => {
  it("gates availability on capability, session id and store", async () => {
    const store = new MemorySessionStore();
    const disabled = new SessionHandle(store, "s1", { enabled: false });
    expect(disabled.available).toBe(false);
    await expect(disabled.load()).rejects.toMatchObject({
      name: "SessionUnavailableError",
      code: "SESSION_UNAVAILABLE",
    });
    expect(disabled.available === false && new SessionHandle(store, "s1", { enabled: false }).available).toBe(false);

    const noId = new SessionHandle(store, "  ");
    expect(noId.session_id).toBe("");
    expect(noId.available).toBe(false);
    await expect(noId.load()).rejects.toThrow(/session_id/);

    const noStore = new SessionHandle(null, "s1");
    expect(noStore.available).toBe(false);
    await expect(noStore.save({})).rejects.toMatchObject({ code: "SESSION_UNAVAILABLE" });

    const ok = new SessionHandle(store, " s1 ");
    expect(ok.session_id).toBe("s1");
    expect(ok.available).toBe(true);
  });

  it("loads defaults by deep copy, saves/loads JSON, raw bytes and deletes", async () => {
    const store = new MemorySessionStore();
    const handle = new SessionHandle(store, "s1");
    const fallback = { messages: [{ role: "user", content: "hi" }] };
    const loaded = (await handle.load(fallback)) as {
      messages: Array<Record<string, unknown>>;
    };
    expect(loaded).toEqual(fallback);
    loaded.messages.push({ role: "assistant", content: "x" });
    expect(fallback.messages).toHaveLength(1);
    expect(await handle.load()).toEqual({});
    await expect(handle.load("not object")).rejects.toBeInstanceOf(SessionStateError);
    await expect(handle.load({ bad: Number.NaN })).rejects.toBeInstanceOf(SessionStateError);

    const state = { messages: [{ role: "user", content: "hello" }], count: 1 };
    await handle.save(state);
    expect(await handle.load()).toEqual(state);
    await expect(handle.save([1] as never)).rejects.toBeInstanceOf(SessionStateError);
    await expect(handle.save({ bad: Number.NaN })).rejects.toBeInstanceOf(SessionStateError);
    const cyclic: Record<string, unknown> = {};
    cyclic.self = cyclic;
    await expect(handle.save(cyclic)).rejects.toBeInstanceOf(SessionStateError);

    await handle.saveRaw(Uint8Array.from([0, 1, 2]));
    expect(Array.from((await handle.loadRaw())!)).toEqual([0, 1, 2]);
    await handle.delete();
    expect(await handle.loadRaw()).toBeNull();
  });

  it("loads corrupt stored state as SessionStateError", async () => {
    const dir = tempDir();
    writeFileSync(path.join(dir, "bad.session"), "{broken");
    const handle = new SessionHandle(new FileSessionStore(dir), "bad");
    await expect(handle.load()).rejects.toBeInstanceOf(SessionStateError);
    writeFileSync(path.join(dir, "arr.session"), "[1]");
    await expect(new SessionHandle(new FileSessionStore(dir), "arr").load()).rejects.toBeInstanceOf(
      SessionStateError,
    );
  });

  it("edit saves only on normal completion and supports both invocation forms", async () => {
    const store = new MemorySessionStore();
    const handle = new SessionHandle(store, "s1");
    await handle.edit({ messages: [] as unknown[] }, (state) => {
      (state.messages as unknown[]).push("a");
    });
    expect(await handle.load()).toEqual({ messages: ["a"] });

    await expect(
      handle.edit({ messages: [] }, (state) => {
        (state.messages as unknown[]).push("b");
        throw new Error("fail");
      }),
    ).rejects.toThrow("fail");
    expect(await handle.load()).toEqual({ messages: ["a"] });

    await handle.edit((state: Record<string, unknown>) => {
      state.other = 1;
    });
    expect(await handle.load()).toEqual({ messages: ["a"], other: 1 });
    await expect(handle.edit("not function" as never)).rejects.toBeInstanceOf(SessionStateError);
  });
});

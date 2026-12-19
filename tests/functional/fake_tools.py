"""Cross-platform fake external tools for Levier functional tests.

The helper compiles one small Go program once per test process. Copies named
`docker`/`docker.exe` are placed in a temporary PATH directory; behavior is
controlled through environment variables and every invocation is appended as a
JSON record so tests can assert argv/env/stdin/stdio forwarding.
"""

from __future__ import annotations

import json
import os
import shutil
import subprocess
import tempfile
from pathlib import Path
from typing import Mapping

ROOT = Path(__file__).resolve().parents[2]

_FAKE_SOURCE = r'''package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type record struct {
	Tool string            `json:"tool"`
	Args []string          `json:"args"`
	Cwd  string            `json:"cwd"`
	Env  map[string]string `json:"env,omitempty"`
	Stdin string           `json:"stdin,omitempty"`
}

func main() {
	stdinData := []byte{}
	if os.Getenv("FAKE_TOOL_READ_STDIN") == "1" || os.Getenv("FAKE_TOOL_ECHO_STDIN") == "1" {
		stdinData, _ = io.ReadAll(os.Stdin)
	}
	env := map[string]string{}
	if capture := os.Getenv("FAKE_TOOL_CAPTURE_ENV"); capture != "" {
		for _, key := range strings.Split(capture, ",") {
			key = strings.TrimSpace(key)
			if key != "" {
				if value, ok := os.LookupEnv(key); ok {
					env[key] = value
				}
			}
		}
	}
	cwd, _ := os.Getwd()
	entry := record{
		Tool:  filepath.Base(os.Args[0]),
		Args:  append([]string{}, os.Args[1:]...),
		Cwd:   cwd,
		Env:   env,
		Stdin: string(stdinData),
	}
	if logPath := os.Getenv("FAKE_TOOL_RECORD"); logPath != "" {
		if encoded, err := json.Marshal(entry); err == nil {
			if file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
				_, _ = file.Write(append(encoded, '\n'))
				_ = file.Close()
			}
		}
	}
	if value := os.Getenv("FAKE_TOOL_STDOUT"); value != "" {
		fmt.Fprintln(os.Stdout, value)
	}
	if value := os.Getenv("FAKE_TOOL_STDERR"); value != "" {
		fmt.Fprintln(os.Stderr, value)
	}
	if os.Getenv("FAKE_TOOL_ECHO_STDIN") == "1" && len(stdinData) > 0 {
		_, _ = os.Stdout.Write(stdinData)
	}
	if value := os.Getenv("FAKE_TOOL_SLEEP_MS"); value != "" {
		if ms, err := strconv.Atoi(value); err == nil && ms > 0 {
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
	}
	if value := os.Getenv("FAKE_TOOL_EXIT"); value != "" {
		if code, err := strconv.Atoi(value); err == nil {
			os.Exit(code)
		}
	}
}
'''

_CACHE_DIR: tempfile.TemporaryDirectory[str] | None = None
_CACHE_BINARY: Path | None = None


def fake_tool_binary() -> Path:
    global _CACHE_DIR, _CACHE_BINARY
    if _CACHE_BINARY is not None and _CACHE_BINARY.is_file():
        return _CACHE_BINARY
    _CACHE_DIR = tempfile.TemporaryDirectory(prefix="levier-functional-tools-")
    root = Path(_CACHE_DIR.name)
    source = root / "faketool.go"
    source.write_text(_FAKE_SOURCE, encoding="utf-8")
    go = shutil.which("go")
    if not go:
        raise RuntimeError("go executable is required to build fake tool binaries")
    suffix = ".exe" if os.name == "nt" else ""
    binary = root / f"faketool{suffix}"
    completed = subprocess.run(
        [go, "build", "-o", str(binary), str(source)],
        cwd=str(ROOT),
        capture_output=True,
        text=True,
        check=False,
    )
    if completed.returncode != 0:
        raise RuntimeError(f"build fake tool failed: {completed.stderr}")
    _CACHE_BINARY = binary
    return binary


def install_fake_tool(directory: Path, name: str) -> Path:
    directory.mkdir(parents=True, exist_ok=True)
    suffix = ".exe" if os.name == "nt" else ""
    if not name.lower().endswith(suffix) and suffix:
        name = name + suffix
    destination = directory / name
    shutil.copy2(fake_tool_binary(), destination)
    if os.name != "nt":
        destination.chmod(0o755)
    return destination


def prepend_path(env: Mapping[str, str], directory: Path) -> dict[str, str]:
    merged = dict(env)
    value = str(directory)
    existing = merged.get("PATH")
    if existing is None:
        for key in list(merged):
            if key.lower() == "path":
                existing = merged.pop(key)
                break
    merged["PATH"] = value + (os.pathsep + existing if existing else "")
    return merged


def read_tool_records(path: Path) -> list[dict]:
    if not path.is_file():
        return []
    records: list[dict] = []
    for line in path.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line:
            continue
        try:
            records.append(json.loads(line))
        except json.JSONDecodeError:
            # A concurrent writer may leave a partial trailing line.
            continue
    return records

#!/usr/bin/env python3
"""Sync the canonical profile resolver into the two Python SDK packages.

Usage:
    python scripts/sync_sdk_profile.py
    python scripts/sync_sdk_profile.py --check
"""

from __future__ import annotations

import argparse
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parents[1]
SOURCE = ROOT / "contracts" / "sdk" / "profile_resolution.py"
TARGETS = [
    ROOT / "sdk" / "python" / "src" / "levier_app" / "_profile_resolution.py",
    ROOT / "execution" / "runtime_sdk" / "src" / "levier_runtime" / "_profile_resolution.py",
]


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="verify vendored copies match")
    args = parser.parse_args(argv)
    canonical = SOURCE.read_text(encoding="utf-8")
    if args.check:
        stale = []
        for target in TARGETS:
            if not target.exists() or target.read_text(encoding="utf-8") != canonical:
                stale.append(str(target.relative_to(ROOT)))
        if stale:
            print("profile resolver is out of sync: " + ", ".join(stale), file=sys.stderr)
            return 1
        print("SDK profile resolver copies match canonical contract")
        return 0
    for target in TARGETS:
        target.write_text(canonical, encoding="utf-8", newline="\n")
        print(f"wrote {target.relative_to(ROOT)}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

#!/usr/bin/env python3
"""Walk every key and tab against a throwaway config and assert two things:
the app never panics, and merely looking around never rewrites your settings.

    go build -o /tmp/tock . && TOCK_CONFIG=$(mktemp -d)/config.toml \
      TOCK_BIN=/tmp/tock python3 scripts/sanity/tour.py
"""
import hashlib
import os
import shutil
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
BIN = os.environ.get("TOCK_BIN") or shutil.which("tock") or "tock"
CFG = os.environ["TOCK_CONFIG"]

CASES = [
    ("read: tabs 1-7", ["1", "2", "3", "4", "5", "6", "7", "\x1b"]),
    ("read: overlays", [",", "\x1b", "r", "\x1b", "g", "\x1b", "p", "\x1b", ":", "\x1b", "?", "\x1b", "e", "\x1b"]),
    ("read: nav", ["1", "j", "j", "k", "2", "j", "j", "3", "j", "k", "4", "j", "k", "5", "j", "k", "6", "j", "k", "7", "j", "k"]),
    ("harmless: t/ranges", ["t", "r", "\x15", "7d", "\r", "t"]),
    ("harmless: sort/search", ["2", "s", "s", "s", "/", "abc", "\x1b", "o", "o"]),
    ("harmless: ai filter", ["2", "a", "a", "a"]),
]


def digest():
    try:
        with open(CFG, "rb") as fh:
            return hashlib.sha1(fh.read()).hexdigest()[:12]
    except FileNotFoundError:
        return "missing"


def drive(keys):
    proc = subprocess.run(
        [sys.executable, os.path.join(HERE, "drive.py"), "|".join(keys)],
        capture_output=True, text=True,
    )
    return proc.returncode == 0, proc.stdout + proc.stderr


def main():
    os.makedirs(os.path.dirname(CFG) or ".", exist_ok=True)
    drive(["1"])  # warm up so the first-run cache fill lands before the baseline
    ok = True
    for name, keys in CASES:
        before = digest()
        alive, out = drive(keys)
        after = digest()
        flag = "ok"
        if not alive:
            flag, ok = "DEAD/PANIC", False
        if before != after:
            flag, ok = "CONFIG CHANGED", False
        print(f"{flag:15s} {name}")
        if flag != "ok":
            print(f"   config {before} -> {after}")
            print("\n".join(out.splitlines()[-20:]))
    print("AUDIT", "PASS" if ok else "FAIL")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())

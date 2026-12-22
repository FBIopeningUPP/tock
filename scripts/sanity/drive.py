#!/usr/bin/env python3
"""Drive the real tock binary through a pty with a sequence of key presses.

    python3 scripts/sanity/tty.py '3|n|alpha|\r'        # keys split on '|'
    python3 scripts/sanity/tty.py '1' --print 20        # also show the last 20 lines

Escapes are honoured (\r, \x1b, \x15 ...). Everything runs against $TOCK_CONFIG,
so point that at a throwaway file. Exits 1 when the app panics or dies early.
"""
import argparse
import os
import pty
import re
import select
import signal
import struct
import sys
import termios
import time
import fcntl

ANSI = re.compile(rb"\x1b\[[0-9;?]*[a-zA-Z]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[()][A-Za-z0-9]")


def pump(fd, seconds, sink):
    end = time.time() + seconds
    while time.time() < end:
        ready, _, _ = select.select([fd], [], [], 0.05)
        if not ready:
            continue
        try:
            data = os.read(fd, 65536)
        except OSError:
            return True
        if not data:
            return True
        sink.append(data)
        if b"[6n" in data:
            os.write(fd, b"\x1b[1;1R")
        if b"11;?" in data:
            os.write(fd, b"\x1b]11;rgb:0b0d/0d11/1217\x1b\\")
    return False


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("keys", nargs="?", default="")
    parser.add_argument("--print", dest="show", type=int, default=0,
                        help="lines of plain-text screen to print afterwards")
    parser.add_argument("--boot", type=float, default=2.0)
    parser.add_argument("--gap", type=float, default=0.35)
    args = parser.parse_args()

    binary = os.environ.get("TOCK_BIN") or "tock"
    cols, rows = int(os.environ.get("SANITY_COLS", 170)), int(os.environ.get("SANITY_ROWS", 48))
    pid, fd = pty.fork()
    if pid == 0:
        os.environ["TERM"] = "xterm-256color"
        os.environ["COLORTERM"] = "truecolor"
        os.environ.pop("NO_COLOR", None)
        os.execv(binary, [binary])
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
    out = []
    pump(fd, args.boot, out)
    os.kill(pid, signal.SIGWINCH)
    dead = pump(fd, 1.2, out)
    for chunk in args.keys.encode().decode("unicode_escape").encode().split(b"|"):
        if dead:
            break
        if chunk:
            os.write(fd, chunk)
        dead = pump(fd, args.gap, out)
    os.kill(pid, signal.SIGWINCH)
    dead = pump(fd, 1.2, out) or dead
    try:
        os.write(fd, b"q")
        time.sleep(0.3)
        os.kill(pid, 9)
    except OSError:
        pass
    os.waitpid(pid, 0) if not dead else None

    text = ANSI.sub(b"", b"".join(out)).decode(errors="replace")
    if args.show:
        print("\n".join(text.splitlines()[-args.show:]))
    if dead or "panic" in text.lower():
        print("tock died while driving", args.keys, file=sys.stderr)
        if "panic" in text.lower():
            i = text.lower().find("panic")
            print(text[max(0, i - 300):i + 600], file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())

#!/usr/bin/env python3
"""Give tracked files and directories mtimes derived from their Git object ids.

Go's test cache keys on the size, mode and mtime of every file a test opens, so
a checkout's fresh mtimes defeat it. A constant mtime would let Go reuse a result
after a same-size content change; an id-derived one changes with the content.
"""
import os
import subprocess
import sys

BASE = 946684800  # 2000-01-01T00:00:00Z


def git(*args):
    return subprocess.run(["git", *args], check=True, stdout=subprocess.PIPE).stdout


def stamp(path, oid):
    t = BASE + int(oid[:7], 16)
    os.utime(path, (t, t), follow_symlinks=False)


def main():
    os.chdir(git("rev-parse", "--show-toplevel").decode().rstrip("\n"))
    for entry in git("ls-files", "-s", "-z").split(b"\0")[:-1]:
        meta, path = entry.split(b"\t", 1)
        mode, oid, _ = meta.decode().split()
        if mode != "160000":  # gitlinks are not checked-out files
            stamp(path, oid)
    for entry in git("ls-tree", "-r", "-d", "-z", "--format=%(objectname) %(path)", "HEAD").split(b"\0")[:-1]:
        oid, path = entry.split(b" ", 1)
        stamp(path, oid.decode())
    stamp(".", git("rev-parse", "HEAD^{tree}").decode().strip())


if __name__ == "__main__":
    sys.exit(main())

#!/usr/bin/env python3
"""Fail when the frontend lockfile resolves a package from another registry.

A lockfile written against a private registry installs on that machine and
nowhere else: CI cannot reach it (#125, #126). Every `resolved` value in
`packages` must start with https://registry.npmjs.org/. An entry with no
`resolved` (the root, a link) is fine. The message names each offending
package and never its URL: a CI log can be public, the registry private.

Usage: python3 -I -B scripts/check-lockfile-registry.py [package-lock.json]
Standard library only.
"""

import json
import sys

DEFAULT = "cmd/sysmon/frontend/package-lock.json"
PREFIX = "https://registry.npmjs.org/"


def offenders(lock):
    """Return the package path of each entry off the public registry."""
    bad = []
    packages = lock.get("packages")
    if not isinstance(packages, dict):
        return bad
    for path, entry in packages.items():
        if not isinstance(entry, dict) or entry.get("link") is True or "resolved" not in entry:
            continue
        resolved = entry["resolved"]
        if not isinstance(resolved, str) or not resolved.startswith(PREFIX):
            bad.append(path or "<root>")
    return bad


def main(argv):
    path = argv[1] if len(argv) > 1 else DEFAULT
    try:
        with open(path, encoding="utf-8") as f:
            lock = json.load(f)
    except (OSError, ValueError) as e:
        print("check-lockfile-registry: cannot read %s: %s" % (path, e), file=sys.stderr)
        return 2
    if not isinstance(lock, dict) or not isinstance(lock.get("packages"), dict):
        print("check-lockfile-registry: %s has no packages map (lockfileVersion 3 expected)" % path,
              file=sys.stderr)
        return 2
    bad = offenders(lock)
    for pkg in bad:
        print("%s: %s: resolved does not start with %s" % (path, pkg, PREFIX), file=sys.stderr)
    if bad:
        print("check-lockfile-registry: %d package(s) resolve outside %s" % (len(bad), PREFIX),
              file=sys.stderr)
        return 1
    print("check-lockfile-registry: every resolved URL is on %s" % PREFIX)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

#!/usr/bin/env python3
"""Prove check-lockfile-registry.py on fixtures: the good lockfile passes and
each bad one fails with the offending package path in its message.

Run: python3 -I -B scripts/check-lockfile-registry-test.py
"""

import os
import subprocess
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
CHECKER = os.path.join(HERE, "check-lockfile-registry.py")
DATA = os.path.join(HERE, "testdata", "lockfile-registry")


def run(path):
    return subprocess.run([sys.executable, "-I", "-B", CHECKER, path],
                          capture_output=True, text=True, check=False)


class CheckLockfileRegistry(unittest.TestCase):
    def test_good_passes(self):
        r = run(os.path.join(DATA, "good.json"))
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_other_host_fails(self):
        r = run(os.path.join(DATA, "bad-host.json"))
        self.assertEqual(r.returncode, 1, r.stderr)
        self.assertIn("node_modules/private-pkg", r.stderr)
        self.assertNotIn("node_modules/left-pad", r.stderr)

    def test_http_fails(self):
        r = run(os.path.join(DATA, "bad-http.json"))
        self.assertEqual(r.returncode, 1, r.stderr)
        self.assertIn("node_modules/a/node_modules/plain-http", r.stderr)

    def test_missing_file_fails(self):
        r = run(os.path.join(DATA, "absent.json"))
        self.assertNotEqual(r.returncode, 0)


if __name__ == "__main__":
    unittest.main()

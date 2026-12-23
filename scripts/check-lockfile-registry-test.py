#!/usr/bin/env python3
"""Prove check-lockfile-registry.py on fixtures: the good lockfile passes and
each bad one fails with the offending package path, and not its URL, in its
message.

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
    def assert_not_printed(self, r, *texts):
        for text in texts:
            self.assertNotIn(text, r.stdout)
            self.assertNotIn(text, r.stderr)

    def test_good_passes(self):
        r = run(os.path.join(DATA, "good.json"))
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_other_host_fails(self):
        r = run(os.path.join(DATA, "bad-host.json"))
        self.assertEqual(r.returncode, 1, r.stderr)
        self.assertIn("node_modules/private-pkg", r.stderr)
        self.assertNotIn("node_modules/left-pad", r.stderr)
        self.assert_not_printed(
            r, "https://npm.example.invalid/private-pkg/-/private-pkg-2.0.0.tgz",
            "npm.example.invalid")

    def test_http_fails(self):
        r = run(os.path.join(DATA, "bad-http.json"))
        self.assertEqual(r.returncode, 1, r.stderr)
        self.assertIn("node_modules/a/node_modules/plain-http", r.stderr)
        # The host alone is part of the required prefix, which is printed, so
        # look for it with the scheme the fixture uses.
        self.assert_not_printed(
            r, "http://registry.npmjs.org/plain-http/-/plain-http-3.0.0.tgz",
            "http://registry.npmjs.org")

    def test_missing_file_fails(self):
        r = run(os.path.join(DATA, "absent.json"))
        self.assertNotEqual(r.returncode, 0)


if __name__ == "__main__":
    unittest.main()

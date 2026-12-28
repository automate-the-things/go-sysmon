#!/usr/bin/env python3
"""Tests for sbom.py, on output of the real tools trimmed to a few packages.

testdata/sbom holds: server.json and server.txt (cyclonedx-gomod bin and
go version -m on sysmon-server), mod.json, npm.json, package-lock.json, and
replaced.json with replaced.txt, the same pair for a binary built with two
replace directives, one to a version and one to a directory.

Run: python3 -I -B scripts/sbom-test.py
Standard library only, no network.
"""

import contextlib
import copy
import importlib.util
import io
import json
import os
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
DATA = os.path.join(HERE, "testdata", "sbom")

_spec = importlib.util.spec_from_file_location("sbom", os.path.join(HERE, "sbom.py"))
sbom = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(sbom)

COMMIT = "0123456789abcdef0123456789abcdef01234567"
VERSION = "v1.2.3"
STD_LINE = "go | std | * | BSD-3-Clause | the Go LICENSE"


def data(name):
    with open(os.path.join(DATA, name), encoding="utf-8") as f:
        return f.read()


def names(bom):
    return {c["name"] for c in bom["components"]}


def component(bom, name):
    return next(c for c in bom["components"] if c["name"] == name)


class SbomTest(unittest.TestCase):
    def setUp(self):
        self.server = json.loads(data("server.json"))
        self.server_text = data("server.txt")
        self.mod = json.loads(data("mod.json"))
        self.npm = json.loads(data("npm.json"))
        self.lock = json.loads(data("package-lock.json"))
        self.digest = next(p["value"] for p in self.server["metadata"]["properties"]
                           if p["name"] == sbom.TOOL_DIGEST_PROPERTY)

    def build(self, overrides=STD_LINE, digest=None):
        return sbom.build(self.mod, self.npm, self.lock, sbom.parse_overrides(overrides), VERSION, COMMIT,
                          [("sysmon-server", digest or self.digest, self.server, self.server_text)])

    def fails(self, pattern, call, *args, **kwargs):
        with self.assertRaisesRegex(sbom.SbomError, pattern):
            call(*args, **kwargs)

    def test_merge_keeps_every_component(self):
        self.server["components"].append(copy.deepcopy(self.server["components"][0]))
        self.npm["components"].append(copy.deepcopy(component(self.npm, "zrender")))
        bom = self.build()["sysmon-server.cdx.json"]
        self.assertEqual(sorted(c["name"] for c in bom["components"]),
                         ["daisyui", "echarts", "esm-env", "github.com/fsnotify/fsnotify", "golang.org/x/sys",
                          "std", "svelte", "tailwindcss", "tslib", "zrender"])
        edges = {d["ref"]: d["dependsOn"] for d in bom["dependencies"]}
        main = edges[bom["metadata"]["component"]["bom-ref"]]
        self.assertIn("svelte@5.63.0", main)
        self.assertIn("pkg:golang/golang.org/x/sys@v0.51.0?type=module", main)
        self.assertIn("esm-env@1.2.2", edges["svelte@5.63.0"])

    def test_licences_copied_by_module_and_version(self):
        self.assertFalse(sbom.has_licence(component(self.server, "github.com/fsnotify/fsnotify")))
        bom = self.build()["sysmon-server.cdx.json"]
        self.assertEqual(component(bom, "github.com/fsnotify/fsnotify")["licenses"],
                         [{"license": {"id": "BSD-3-Clause"}}])
        component(self.mod, "github.com/fsnotify/fsnotify")["version"] = "v1.10.0"
        self.fails(r"sysmon-server.*fsnotify@v1\.10\.1: no licence", self.build)

    def test_missing_licence_fails(self):
        self.fails(r"std@go1\.27\.5: no licence", self.build, overrides="")
        del component(self.npm, "zrender")["licenses"]
        self.fails(r"zrender@6\.1\.0: no licence", self.build)

    def test_missing_version_fails(self):
        bom = self.build()["go-sysmon-1.2.3.cdx.json"]
        for version in (None, "", "(devel)"):
            broken = copy.deepcopy(bom)
            component(broken, "golang.org/x/sys")["version"] = version
            self.fails("golang.org/x/sys@.*: no version", sbom.validate, broken, commit=COMMIT)

    def test_override_supplies_licence(self):
        fsnotify = component(self.mod, "github.com/fsnotify/fsnotify")
        del fsnotify["licenses"]
        line = STD_LINE + "\ngo | github.com/fsnotify/fsnotify | %s | BSD-3-Clause AND MIT | its LICENSE"
        bom = self.build(line % "v1.10.1")["sysmon-server.cdx.json"]
        self.assertEqual(component(bom, "github.com/fsnotify/fsnotify")["licenses"],
                         [{"expression": "BSD-3-Clause AND MIT"}])
        self.assertEqual(component(bom, "std")["licenses"], [{"license": {"id": "BSD-3-Clause"}}])
        self.fails("sbom-licences:2: unused", self.build, line % "v1.10.0")
        fsnotify["licenses"] = [{"license": {"id": "BSD-3-Clause"}}]
        self.fails("sbom-licences:2: unused", self.build, line % "v1.10.1")
        self.fails("sbom-licences:2: unused", self.build,
                   STD_LINE + "\ngo | github.com/jeremyhahn/go-sysmon | v0.0.0 | MIT | nowhere")

    def test_override_for_dev_only_npm_package_is_unused(self):
        for name in ("vite", "zrender"):  # dev only, and one that ships
            del component(self.npm, name)["licenses"]
        shipped = STD_LINE + "\nnpm | zrender | 6.1.0 | BSD-3-Clause | its LICENSE"
        bom = self.build(shipped)["sysmon-server.cdx.json"]
        self.assertEqual(component(bom, "zrender")["licenses"], [{"license": {"id": "BSD-3-Clause"}}])
        version = component(self.npm, "vite")["version"]
        self.fails("sbom-licences:3: unused: no npm component vite@", self.build,
                   shipped + "\nnpm | vite | %s | MIT | its LICENSE" % version)

    def test_malformed_override_fails(self):
        for line, want in (("go | std | * | BSD-3-Clause", "want `ecosystem"),
                           ("go | std | * | BSD-3-Clause | ", "want `ecosystem"),
                           ("cargo | x | 1 | MIT | there", "unknown ecosystem"),
                           ("go | x | * | MIT | there", "must name one version"),
                           ("go | std | go1.27.5 | MIT | there", "must name the version")):
            with self.subTest(line=line):
                self.fails(want, sbom.parse_overrides, line)

    def test_shipped_npm_required(self):
        for name in ("svelte", "esm-env"):  # direct, and one only svelte needs
            with self.subTest(name=name):
                npm = copy.deepcopy(self.npm)
                npm["components"] = [c for c in npm["components"] if c["name"] != name]
                self.fails(name + "@.*ships in the bundle, not in the SBOM", sbom.build, self.mod, npm, self.lock,
                           sbom.parse_overrides(STD_LINE), VERSION, COMMIT, [])
        self.assertIn("vite", names(self.npm))
        for bom in self.build().values():
            self.assertNotIn("vite", names(bom))

    def test_bundled_direct_in_dependencies(self):
        for name in sbom.BUNDLED_DIRECT:
            with self.subTest(name=name):
                lock = copy.deepcopy(self.lock)
                root = lock["packages"][""]
                root["devDependencies"][name] = root["dependencies"].pop(name)
                self.fails(name + ": in the bundle", sbom.shipped_npm, lock)

    def test_npm_licence_matches_installed(self):
        shipped = sbom.shipped_npm(self.lock)
        with tempfile.TemporaryDirectory() as frontend:
            for path, entry in shipped.items():
                os.makedirs(os.path.join(frontend, path))
                with open(os.path.join(frontend, path, "package.json"), "w", encoding="utf-8") as f:
                    json.dump({"license": entry["license"]}, f)
            sbom.check_npm_licences(shipped, frontend)
            shipped["node_modules/tslib"]["license"] = "MIT"
            self.fails("tslib: the lockfile says licence MIT, the installed package.json 0BSD",
                       sbom.check_npm_licences, shipped, frontend)

    def test_modules_match_binary(self):
        sbom.check_modules(self.server, self.server_text)
        for old, new, want in (
                ("\tdep\tgolang.org/x/sys\t", "\tdep\tgolang.org/x/other\t", "other@v0.51.0: in the binary, not"),
                ("v0.51.0", "v0.50.0", r"sys@v0\.51\.0: in the SBOM, not"),
                ("go1.27.5", "go1.27.4", r"std: the SBOM says go1\.27\.5, the binary was built with go1\.27\.4")):
            with self.subTest(new=new):
                self.assertIn(old, self.server_text)
                self.fails(want, sbom.check_modules, self.server, self.server_text.replace(old, new))
        self.server["components"] = [c for c in self.server["components"] if c["name"] != "std"]
        self.fails("std: the SBOM says nothing", sbom.check_modules, self.server, self.server_text)

    def test_replaced_module_matches_binary(self):
        bom, text = json.loads(data("replaced.json")), data("replaced.txt")
        sbom.check_modules(bom, text)
        self.fails(r"errors@v0\.8\.0: in the binary, not", sbom.check_modules, bom,
                   text.replace("v0.9.0", "v0.8.0"))

    def test_sbom_names_its_binary(self):
        bom = self.build()["sysmon-server.cdx.json"]
        self.assertEqual(bom["metadata"]["component"]["hashes"], [{"alg": "SHA-256", "content": self.digest}])
        self.assertEqual(bom["metadata"]["component"]["version"], VERSION)
        self.fails("does not name the binary's SHA-256", sbom.validate, bom, digest="0" * 64)
        self.fails("read another binary", self.build, digest="0" * 64)

    def test_module_sbom_names_commit(self):
        bom = self.build()["go-sysmon-1.2.3.cdx.json"]
        sbom.validate(bom, commit=COMMIT)
        self.assertIn("fyne.io/systray", names(bom))
        self.fails("does not name the commit", sbom.validate, bom, commit="f" * 40)
        del bom["metadata"]["component"]["properties"]
        self.fails("does not name the commit", sbom.validate, bom, commit=COMMIT)

    def test_output_is_stable(self):
        first = {n: sbom.render(b) for n, b in self.build().items()}
        for part in (self.server, self.mod, self.npm):
            part["components"].reverse()
            part["dependencies"].reverse()
        self.npm["metadata"]["timestamp"] = "2030-01-01T00:00:00Z"
        self.npm["serialNumber"] = "urn:uuid:00000000-0000-0000-0000-000000000000"
        self.assertEqual(first, {n: sbom.render(b) for n, b in self.build().items()})

    def test_failure_writes_nothing(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = os.path.join(tmp, "out")
            err = io.StringIO()
            with contextlib.redirect_stderr(err):
                rc = sbom.main(["sbom.py", "merge", "--parts", tmp, "--frontend", tmp, "--overrides", tmp,
                                "--version", VERSION, "--commit", COMMIT, "--out", out, "binary"])
            self.assertEqual(rc, 1)
            self.assertIn("cannot read", err.getvalue())
            self.assertFalse(os.path.exists(out))


if __name__ == "__main__":
    unittest.main()

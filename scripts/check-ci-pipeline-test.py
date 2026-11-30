#!/usr/bin/env python3
"""Tests for check-ci-pipeline.py; `make integration-test-ci-pipeline` runs them.

A fixture repository (a Makefile and .github/workflows/ci.yml) that holds the
row passes; each test breaks one rule in it and requires the checker to name
the break. The last test runs the checker over this repository.
"""

import importlib.util
import os
import subprocess
import sys
import tempfile
import unittest

# Loading the checker as a module must not leave a __pycache__ in scripts/.
sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
SPEC = importlib.util.spec_from_file_location(
    "check_ci_pipeline", os.path.join(HERE, "check-ci-pipeline.py"))
ccp = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(ccp)

DIGEST = "aquasec/trivy@sha256:" + "ab" * 32
FULL = ccp.FULL_TIER

MAKEFILE = f"""\
ALL_SHAPES := default server integration
TEST_SHAPES := default server
BUILD_SHAPES := default server
SHAPE_default :=
SHAPE_server := prometheus
SHAPE_integration := integration
TRIVY_SCANNER := {DIGEST}

vet: $(addprefix vet-shape-,$(ALL_SHAPES))
lint: $(addprefix lint-shape-,$(ALL_SHAPES))
gosec: $(addprefix gosec-shape-,$(ALL_SHAPES))
test: $(addprefix test-shape-,$(TEST_SHAPES))
vulncheck: $(addprefix vulncheck-shape-,$(BUILD_SHAPES))
integration-test: SHELL := /bin/bash
integration-test:
\techo run
%-shape-%:
\techo $@
scan-image:
\tdocker create $(TRIVY_SCANNER) image --input /tmp/scan.tar
"""

CI = f"""\
name: CI
on:
  push:
    # a comment
    branches: [main]
  pull_request:
    branches: [main]
  workflow_dispatch:

jobs:
  lint:
    runs-on: ubuntu-latest
    steps:
      - run: make vet
      - run: make lint
  test:
    runs-on: ubuntu-latest
    steps:
      - run: make test
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make build
  bundle:
    runs-on: ubuntu-latest
    steps:
      - run: make check-bundle-current
  security:
    if: {FULL}
    runs-on: ubuntu-latest
    steps:
      - run: make vulncheck
      - run: make gosec
  integration:
    if: {FULL}
    runs-on: ubuntu-latest
    steps:
      - run: make integration-test
  image:
    if: {FULL}
    runs-on: ubuntu-latest
    steps:
      - run: |
          # aquasec/trivy:latest, pinned by digest
          docker create --name s {DIGEST} image --input /tmp/x.tar
  ci-passed:
    runs-on: ubuntu-latest
    needs: [lint, test, build, bundle, security, integration, image]
    if: always()
    steps:
      - run: |
          check lint        "${{{{ needs.lint.result }}}}"
          check test        "${{{{ needs.test.result }}}}"
          check build       "${{{{ needs.build.result }}}}"
          check bundle      "${{{{ needs.bundle.result }}}}"
          full  security    "${{{{ needs.security.result }}}}"
          full  integration "${{{{ needs.integration.result }}}}"
          full  image       "${{{{ needs.image.result }}}}"
"""


class CheckCIPipeline(unittest.TestCase):
    def run_fixture(self, makefile=MAKEFILE, ci=CI, extra=None):
        with tempfile.TemporaryDirectory() as root:
            os.makedirs(os.path.join(root, ".github", "workflows"))
            with open(os.path.join(root, "Makefile"), "w") as f:
                f.write(makefile)
            with open(os.path.join(root, ".github/workflows/ci.yml"), "w") as f:
                f.write(ci)
            for name, text in (extra or {}).items():
                with open(os.path.join(root, ".github/workflows", name), "w") as f:
                    f.write(text)
            return ccp.check(root)

    def assertFlags(self, errors, fragment):
        self.assertTrue(any(fragment in e for e in errors),
                        f"no error mentions {fragment!r}: {errors}")

    def test_a_pipeline_that_holds_the_row_passes(self):
        self.assertEqual(self.run_fixture(), [])

    # Every shipped build-tag set.

    def test_vet_missing_a_shape_fails(self):
        mk = MAKEFILE.replace("vet: $(addprefix vet-shape-,$(ALL_SHAPES))",
                              "vet: vet-shape-default")
        self.assertFlags(self.run_fixture(makefile=mk),
                         "`vet` does not run in shape(s) server, integration")

    def test_lint_missing_a_shape_fails(self):
        mk = MAKEFILE.replace("lint: $(addprefix lint-shape-,$(ALL_SHAPES))",
                              "lint: lint-shape-default lint-shape-server")
        self.assertFlags(self.run_fixture(makefile=mk),
                         "`lint` does not run in shape(s) integration")

    def test_gosec_missing_a_shape_fails(self):
        mk = MAKEFILE.replace("gosec: $(addprefix gosec-shape-,$(ALL_SHAPES))",
                              "gosec: gosec-shape-default")
        self.assertFlags(self.run_fixture(makefile=mk), "`gosec` does not run")

    def test_vulncheck_missing_a_build_fails(self):
        mk = MAKEFILE.replace(
            "vulncheck: $(addprefix vulncheck-shape-,$(BUILD_SHAPES))",
            "vulncheck: vulncheck-shape-default")
        self.assertFlags(self.run_fixture(makefile=mk),
                         "`vulncheck` does not run in shape(s) server")

    def test_a_shape_left_out_of_the_tests_fails(self):
        mk = MAKEFILE.replace("TEST_SHAPES := default server",
                              "TEST_SHAPES := default")
        self.assertFlags(self.run_fixture(makefile=mk),
                         "TEST_SHAPES leaves out shape(s) server")

    def test_a_scan_ci_does_not_run_fails(self):
        ci = CI.replace("      - run: make gosec\n", "")
        self.assertFlags(self.run_fixture(ci=ci), "no job runs `make gosec`")

    def test_vet_only_in_the_full_tier_fails(self):
        ci = CI.replace("      - run: make vet\n", "").replace(
            "      - run: make gosec\n", "      - run: make gosec vet\n")
        self.assertFlags(self.run_fixture(ci=ci),
                         "the PR tier does not run `make vet`")

    # Two tiers.

    def test_a_pr_tier_job_behind_a_condition_fails(self):
        ci = CI.replace("  test:\n    runs-on",
                        f"  test:\n    if: {FULL}\n    runs-on")
        self.assertFlags(self.run_fixture(ci=ci), "PR-tier job `test` has `if:")

    def test_a_full_tier_job_on_every_pr_fails(self):
        ci = CI.replace(f"  integration:\n    if: {FULL}\n",
                        "  integration:\n")
        self.assertFlags(self.run_fixture(ci=ci),
                         "full-tier job `integration` does not carry")

    def test_the_label_read_from_the_event_fails(self):
        ci = CI.replace(f"  image:\n    if: {FULL}",
                        "  image:\n    if: github.event.label.name == 'ci:full'")
        self.assertFlags(self.run_fixture(ci=ci),
                         "full-tier job `image` does not carry")

    def test_the_gate_missing_a_job_fails(self):
        ci = CI.replace("security, integration, image]", "security, image]")
        self.assertFlags(self.run_fixture(ci=ci),
                         "`ci-passed` does not need `integration`")

    def test_the_gate_reading_a_tier_wrongly_fails(self):
        ci = CI.replace('check test        "', 'full  test        "')
        self.assertFlags(self.run_fixture(ci=ci),
                         "`ci-passed` does not read `test` with `check`")

    def test_listening_for_labels_fails(self):
        ci = CI.replace("  pull_request:\n",
                        "  pull_request:\n    types: [opened, labeled]\n")
        self.assertFlags(self.run_fixture(ci=ci), "listens for labeled")

    def test_no_dispatch_fails(self):
        ci = CI.replace("  workflow_dispatch:\n", "")
        self.assertFlags(self.run_fixture(ci=ci), "workflow_dispatch")

    # Pinned tools.

    def test_a_latest_image_fails(self):
        mk = MAKEFILE.replace("docker create $(TRIVY_SCANNER)",
                              "docker run aquasec/trivy:latest")
        errors = self.run_fixture(makefile=mk)
        self.assertFlags(errors, "aquasec/trivy:latest is not a pinned version")
        self.assertFlags(errors, "is not pinned by digest")

    def test_a_latest_image_in_another_workflow_fails(self):
        wf = "jobs:\n  a:\n    steps:\n      - run: docker run alpine/git:latest\n"
        self.assertFlags(self.run_fixture(extra={"other.yml": wf}),
                         ".github/workflows/other.yml:4: alpine/git:latest")

    def test_two_trivy_digests_fail(self):
        mk = MAKEFILE.replace(f"TRIVY_SCANNER := {DIGEST}",
                              "TRIVY_SCANNER := aquasec/trivy@sha256:" + "cd" * 32)
        self.assertFlags(self.run_fixture(makefile=mk),
                         "the Trivy digest differs")

    def test_no_pinned_scanner_fails(self):
        mk = MAKEFILE.replace(f"TRIVY_SCANNER := {DIGEST}\n", "")
        self.assertFlags(self.run_fixture(makefile=mk),
                         "TRIVY_SCANNER is not set")

    # No host Docker socket.

    def test_a_socket_mount_in_the_makefile_fails(self):
        mk = MAKEFILE.replace(
            "docker create $(TRIVY_SCANNER)",
            "docker run -v /var/run/docker.sock:/var/run/docker.sock $(TRIVY_SCANNER)")
        self.assertFlags(self.run_fixture(makefile=mk),
                         "Makefile:20: uses the host Docker socket")

    def test_a_socket_in_a_workflow_fails(self):
        ci = CI.replace("docker create --name s",
                        "docker create -v /run/docker.sock:/run/docker.sock --name s")
        self.assertFlags(self.run_fixture(ci=ci), "uses the host Docker socket")

    def test_a_comment_naming_the_socket_passes(self):
        ci = CI.replace("      - run: make build\n",
                        "      # never the host docker.sock\n      - run: make build\n")
        self.assertEqual(self.run_fixture(ci=ci), [])

    # This repository.

    def test_this_repository_holds_the_row(self):
        proc = subprocess.run(
            [sys.executable, "-I", os.path.join(HERE, "check-ci-pipeline.py"), ROOT],
            capture_output=True, text=True, check=False)
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)


if __name__ == "__main__":
    unittest.main()

"""code-review.yml v5.20.7, code-review-claude.yml v1.3.5 and
code-review-on-ci.yml v1.1.2 (Tenant order): CI Passed is its newest check run
on the head.

A re-run of CI adds a `CI Passed` check run on the head and leaves the older
one. Every site that reads the gate takes the GitHub Actions app's run with
the highest id:

  G  the jq program at each of the four sites (code-review.yml's lib
     `ci_gate_state` and its norunner job, code-review-claude.yml's wait,
     code-review-on-ci.yml's `ci_gate_state`), run with jq on these cases:
     skipped then success, cancelled beside success (in either order),
     success then failure, success then a run in progress, success then
     skipped, another app's newer green run, none.
  E  the on-ci step, run against a stub curl: an older skipped run beside a
     green re-run goes on to look for the pull request; a newer failure stops.
  W  wiring: Docs Gate runs this suite.

Run: python3 -I software/templates/github-actions/testdata/code-review-v5207-tests.py
"""
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
GA = os.path.dirname(HERE)
SRC = {n: open(os.path.join(GA, n)).read() for n in ("code-review.yml", "code-review-claude.yml", "code-review-on-ci.yml")}
FAILS = []
H = "a" * 40


def check(cond, msg):
    print(("ok   " if cond else "FAIL ") + msg)
    if not cond:
        FAILS.append(msg)


PROG = re.compile(r"""jq -r '\s*(\[\.check_runs\[\]\? \| select\(\.name == "CI Passed".*?end)'""", re.S)
SITES = []
# v5.21.0: code-review.yml's two gate copies read CI Passed too (ruling 2029 (b): a no-code head passes on green).
for name, want in (("code-review.yml", 4), ("code-review-claude.yml", 1), ("code-review-on-ci.yml", 1)):
    progs = PROG.findall(SRC[name])
    check(len(progs) == want, f"G {name} has {want} CI Passed program(s): {len(progs)}")
    SITES += [(f"{name}#{i + 1}", p) for i, p in enumerate(progs)]
check(all("max_by(.id)" in p for _, p in SITES), "G every site takes the run with the highest id")


def run(cid, status, conclusion=None, app="github-actions"):
    r = {"id": cid, "name": "CI Passed", "app": {"slug": app}, "status": status}
    if conclusion is not None:
        r["conclusion"] = conclusion
    return r


CASES = [
    ("skipped, then a green re-run", [run(1, "completed", "skipped"), run(2, "completed", "success")], "success"),
    ("cancelled beside success, the green run newer, listed first", [run(9, "completed", "success"), run(4, "completed", "cancelled")], "success"),
    ("cancelled beside success, the green run newer, listed last", [run(4, "completed", "cancelled"), run(9, "completed", "success")], "success"),
    ("failed, then a green re-run", [run(1, "completed", "failure"), run(2, "completed", "success")], "success"),
    ("success, then a newer failure", [run(1, "completed", "success"), run(2, "completed", "failure")], "failure"),
    ("success, then a newer run in progress", [run(1, "completed", "success"), run(2, "in_progress")], "pending"),
    ("success, then a newer skipped run", [run(1, "completed", "success"), run(2, "completed", "skipped")], "failure"),
    ("success, and another app's newer green run", [run(1, "completed", "failure"), run(5, "completed", "success", app="other-app")], "failure"),
    ("only another app's run", [run(5, "completed", "success", app="other-app")], "none"),
    ("one green run", [run(3, "completed", "success")], "success"),
    ("no run", [], "none"),
]

if shutil.which("jq") is None:
    check(False, "G jq is on PATH")
else:
    for label, runs, want in CASES:
        got = {}
        for site, prog in SITES:
            r = subprocess.run(["jq", "-r", prog], input=json.dumps({"check_runs": runs}), capture_output=True, text=True)
            got[site] = r.stdout.strip() if r.returncode == 0 else f"rc {r.returncode}: {r.stderr.strip()}"
        check(set(got.values()) == {want}, f"G {label}: {want} at every site ({got})")
    r = subprocess.run(["jq", "-r", SITES[0][1]], input="{}", capture_output=True, text=True)
    check(r.stdout.strip() == "none", f"G a response with no check_runs is none ({r.stdout.strip()!r})")


# ---- E: the on-ci step against a stub curl ------------------------------------------------------
def stub_dir(d, routes):
    sd = pathlib.Path(d, "bin")
    sd.mkdir(exist_ok=True)
    pathlib.Path(d, "routes.json").write_text(json.dumps(routes))
    st = sd / "curl"
    st.write_text("#!/usr/bin/env python3\n" + r'''
import json, os, sys
a = sys.argv[1:]
m, url, i = "GET", "", 0
while i < len(a):
    if a[i] == "-X": m = a[i + 1]; i += 1
    elif a[i].startswith("http"): url = a[i]
    i += 1
with open(os.environ["STUB_DIR"] + "/calls.txt", "a") as f:
    f.write(m + " " + url + "\n")
for rm, sub, st, b in json.load(open(os.environ["STUB_DIR"] + "/routes.json")):
    if rm == m and sub in url:
        sys.stdout.write(json.dumps(b)); sys.exit(0)
sys.exit(22)
''')
    st.chmod(0o755)
    return str(sd)


m = re.search(r"\n      - name: Re-run the Code Review runs that waited for CI Passed\n(.*?)(?=\n      - name: |\Z)", SRC["code-review-on-ci.yml"], re.S)
check(m is not None, "E the on-ci re-run step is found")
if m and shutil.which("jq"):
    body = re.search(r"\n        run: \|\n(.*?)(?=\n\S|\n        [a-z-]+:|\Z)", "\n" + m.group(1) + "\n", re.S).group(1)
    for label, runs, want_pr in (
        ("an older skipped run beside a green re-run", [run(7, "completed", "skipped"), run(8, "completed", "success")], True),
        ("an older cancelled run beside a green re-run", [run(8, "completed", "success"), run(7, "completed", "cancelled")], True),
        ("a newer failure after a green run", [run(7, "completed", "success"), run(8, "completed", "failure")], False),
    ):
        with tempfile.TemporaryDirectory() as d:
            pd = stub_dir(d, [["GET", "/check-runs", 200, {"check_runs": runs}], ["GET", "/pulls", 200, []]])
            env = {"PATH": pd + ":" + os.environ.get("PATH", "/usr/bin:/bin"), "HEAD_SHA": H, "GH_TOKEN": "t",
                   "API": "https://api.github.com/repos/o/r", "GUARD_STEP": "g", "RERUN_WAIT": "0",
                   "RERUN_MAX_ATTEMPT": "5", "POLL": "1", "STUB_DIR": d}
            r = subprocess.run(["bash", "-c", body], capture_output=True, text=True, timeout=60, env=env)
            out = r.stdout + r.stderr
            asked = "/pulls" in pathlib.Path(d, "calls.txt").read_text() if pathlib.Path(d, "calls.txt").exists() else False
            if want_pr:
                ok = r.returncode == 0 and asked and "No open PR" in out and "nothing to re-run" not in out
            else:
                ok = r.returncode == 0 and not asked and "is failure; nothing to re-run" in out
            check(ok, f"E on-ci, {label}: {'looks for the pull request' if want_pr else 'stops: failure'} ({r.returncode} {out[-200:]!r})")

# ---- W: wiring ----------------------------------------------------------------------------------
root = pathlib.Path(HERE).parents[3]
dci = root / ".github/workflows/docs-ci.yml"
if dci.exists():
    check("code-review-v5207-tests.py" in dci.read_text(), "W docs-ci runs this suite")

print()
if FAILS:
    print(f"FAILED: code-review v5.20.7 tests, {len(FAILS)} failures")
    sys.exit(1)
print("PASSED: code-review v5.20.7 tests, 0 failures")

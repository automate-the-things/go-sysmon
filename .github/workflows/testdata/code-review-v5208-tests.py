"""code-review.yml v5.20.8 (Tenant order): each Codex-unavailable marker is a
new comment.

The error step ("Report a pipeline error on the pull request") finds this
head's newest codex-review:error comment and edits it. code-review-claude.yml
refuses an edited marker (v1.3.0), so a round whose Codex is unavailable must
post a new comment.

  P  the error step, run with a stub lib.sh (api, api_all, load_token) and a
     stub curl (the dispatch):
       no comment yet, Codex unavailable          -> POST
       an ordinary error comment, then Codex unavailable on the same head
                                                  -> POST, the old one untouched
       a second Codex failure on a head that already has an unavailable
       comment                                    -> POST again
       an error comment, then an ordinary error   -> PATCH of that comment
       no comment yet, an ordinary error          -> POST
     Each new comment carries the unavailable marker for its own round.
  C  code-review-claude.yml's marker selection, run with jq on the comments
     the second failure leaves (the old edited one, the new one): it takes the
     new comment, unedited, with the new round.
  W  wiring: Docs Gate runs this suite.

Run: python3 -I software/templates/github-actions/testdata/code-review-v5208-tests.py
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
WF = open(os.path.join(GA, "code-review.yml")).read()
CL = open(os.path.join(GA, "code-review-claude.yml")).read()
FAILS = []
H = "b" * 40
REVIEWER = "review-bot"


def check(cond, msg):
    print(("ok   " if cond else "FAIL ") + msg)
    if not cond:
        FAILS.append(msg)


def step_run(text, name):
    """The `run: |` block of the named step: its lines indented ten spaces or blank."""
    lines = text.split("\n")
    try:
        i = lines.index("      - name: " + name)
    except ValueError:
        return None
    while i < len(lines) and lines[i] != "        run: |":
        i += 1
    out = []
    for line in lines[i + 1:]:
        if line.strip() and not line.startswith(" " * 10):
            break
        out.append(line[10:])
    return "\n".join(out).rstrip() + "\n" if out else None

BODY = step_run(WF, "Report a pipeline error on the pull request")
check(BODY is not None, "P the error step is found")
check(BODY is not None and 'if [ -n "$id" ] && [ -z "$unavail" ]; then' in BODY,
      "P the error step edits only when the round carries no unavailable marker")

LIB = r'''
load_token() { :; }
api_all() { cat "$STUB_DIR/comments.json"; }
api() {
  echo "$1 $2" >> "$STUB_DIR/calls.txt"
  if [ -n "${3:-}" ]; then cp "$3" "$STUB_DIR/sent-$(wc -l < "$STUB_DIR/calls.txt" | tr -d ' ').json"; fi
  echo '{}'
}
'''

CURL = "#!/bin/sh\necho \"curl $*\" >> \"$STUB_DIR/curl.txt\"\nprintf 204\n"


def error_comment(cid, round_=None, edited=False):
    body = f"<!-- codex-review:error head={H} -->\n"
    if round_ is not None:
        body += f"<!-- codex-review:unavailable head={H} round={round_} tier=deep -->\n"
    body += "Codex review did not complete."
    t = "2026-01-01T00:00:00Z"
    return {"id": cid, "user": {"login": REVIEWER}, "body": body, "created_at": t,
            "updated_at": "2026-01-01T01:00:00Z" if edited else t}


def run_step(comments, unavailable, round_):
    with tempfile.TemporaryDirectory() as d:
        work = pathlib.Path(d, "work")
        work.mkdir()
        (work / "lib.sh").write_text(LIB)
        (work / "error").write_text("the reason")
        if unavailable:
            (work / "codex-unavailable").write_text("usage limit")
        pathlib.Path(d, "comments.json").write_text(json.dumps(comments))
        bd = pathlib.Path(d, "bin")
        bd.mkdir()
        (bd / "curl").write_text(CURL)
        (bd / "curl").chmod(0o755)
        env = {"PATH": str(bd) + ":" + os.environ.get("PATH", "/usr/bin:/bin"), "STUB_DIR": d, "WORK": str(work),
               "FORGE": "github", "EVENT_SHA": H, "PR_NUM": "7", "REVIEWER": REVIEWER,
               "REPO_API": "https://api.github.com/repos/o/r", "ROUND": str(round_), "TIER": "deep",
               "ACTIONS_TOKEN": "<actions-token>", "DEFAULT_BRANCH": "main", "GITHUB_STEP_SUMMARY": str(pathlib.Path(d, "summary"))}
        r = subprocess.run(["bash", "-e", "-o", "pipefail", "-c", BODY], capture_output=True, text=True, timeout=60, env=env)
        calls = pathlib.Path(d, "calls.txt").read_text().split("\n") if pathlib.Path(d, "calls.txt").exists() else []
        calls = [c for c in calls if c]
        sent = pathlib.Path(d, "sent-1.json")
        body = json.loads(sent.read_text())["body"] if sent.exists() else ""
        return r.returncode, calls, body, r.stdout + r.stderr


MARK = lambda n: f"<!-- codex-review:unavailable head={H} round={n} tier=deep -->"

if BODY and shutil.which("jq"):
    for label, comments, unavailable, round_, want_call, want_mark in (
        ("no comment yet, Codex unavailable", [], True, 1, "POST /issues/7/comments", MARK(1)),
        ("an ordinary error comment, then Codex unavailable on the same head", [error_comment(11)], True, 2,
         "POST /issues/7/comments", MARK(2)),
        ("a second Codex failure on a head that already has an unavailable comment", [error_comment(11, 1)], True, 2,
         "POST /issues/7/comments", MARK(2)),
        ("an error comment, then an ordinary error", [error_comment(11)], False, 2, "PATCH /issues/comments/11", None),
        ("no comment yet, an ordinary error", [], False, 1, "POST /issues/7/comments", None),
    ):
        rc, calls, body, out = run_step(comments, unavailable, round_)
        ok = rc == 0 and calls == [want_call]
        if want_mark:
            ok = ok and body.split("\n")[1] == want_mark
        else:
            ok = ok and "codex-review:unavailable" not in body
        check(ok, f"P {label}: {want_call}{', marker round ' + str(round_) if want_mark else ''} ({rc} {calls} {out[-200:]!r})")
elif BODY:
    check(False, "P jq is on PATH")

# ---- C: code-review-claude.yml takes the new, unedited marker ------------------------------------
m = re.search(r"""mk=\$\(jq -c --arg u "\$REVIEWER" --arg s "\$EVENT_SHA" '(.*?)' <<<"\$cm"\)""", CL, re.S)
check(m is not None, "C code-review-claude.yml's marker selection is found")
if m and shutil.which("jq"):
    old = error_comment(11, 1, edited=True)
    new = error_comment(12, 2)
    r = subprocess.run(["jq", "-c", "--arg", "u", REVIEWER, "--arg", "s", H, m.group(1)],
                       input=json.dumps([old, new]), capture_output=True, text=True)
    got = json.loads(r.stdout) if r.returncode == 0 and r.stdout.strip() else None
    check(got is not None and got.get("e") is True and got.get("r") == "2" and got.get("c") == "unavailable",
          f"C after a second failure the Claude fallback takes the new comment, unedited, round 2 ({r.stdout.strip()!r})")
    r = subprocess.run(["jq", "-c", "--arg", "u", REVIEWER, "--arg", "s", H, m.group(1)],
                       input=json.dumps([old]), capture_output=True, text=True)
    got = json.loads(r.stdout) if r.returncode == 0 and r.stdout.strip() else None
    check(got is not None and got.get("e") is False,
          f"C an edited marker alone is still seen as edited ({r.stdout.strip()!r})")

# ---- W: wiring ----------------------------------------------------------------------------------
root = pathlib.Path(HERE).parents[3]
dci = root / ".github/workflows/docs-ci.yml"
if dci.exists():
    check("code-review-v5208-tests.py" in dci.read_text(), "W docs-ci runs this suite")

print()
if FAILS:
    print(f"FAILED: code-review v5.20.8 tests, {len(FAILS)} failures")
    sys.exit(1)
print("PASSED: code-review v5.20.8 tests, 0 failures")

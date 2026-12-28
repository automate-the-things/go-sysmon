#!/usr/bin/env python3
"""Merge tool output into one CycloneDX SBOM per artifact, and check each one.

`make sbom` runs the tools and calls this once. It reads, from --parts:

  mod.json              cyclonedx-gomod mod -std -licenses, on the checkout
  npm.json              npm sbom, on the frontend lockfile
  <binary name>.json    cyclonedx-gomod bin -std, on that binary
  <binary name>.txt     go version -m, on that binary

and writes, to --out, <binary name>.cdx.json for each binary and
go-sysmon-<version>.cdx.json for the Go module. Every binary embeds the
dashboard, so the npm packages in its bundle are components of every file.

A component without a version or a licence fails, and so does a file that
disagrees with the binary or the lockfile it was made from. Nothing is written
unless every file passes. The same input gives the same bytes.

Usage: python3 -I -B scripts/sbom.py merge --parts DIR --out DIR ... BINARY...
Standard library only.
"""

import argparse
import copy
import hashlib
import json
import os
import sys
import uuid

SPEC_VERSION = "1.6"
SCHEMA = "http://cyclonedx.org/schema/bom-1.6.schema.json"

# The packages the bundle imports directly. The lockfile cannot show that a
# bundled package sits in devDependencies, so these are named here.
BUNDLED_DIRECT = ("echarts", "svelte", "daisyui", "tailwindcss")

# Properties of the main component that say which artifact a file describes.
COMMIT_PROPERTY = "go-sysmon:commit"
# What cyclonedx-gomod records about the binary it read.
TOOL_DIGEST_PROPERTY = "cdx:gomod:binary:hash:SHA-256"

PURL_PREFIX = {"go": "pkg:golang/", "npm": "pkg:npm/"}


class SbomError(Exception):
    """One or more reasons an SBOM cannot be made; `problems` lists them."""

    def __init__(self, problems):
        self.problems = [problems] if isinstance(problems, str) else list(problems)
        super().__init__("; ".join(self.problems))


def load(path):
    """Return the JSON object in the file at path."""
    try:
        with open(path, encoding="utf-8") as f:
            data = json.load(f)
    except (OSError, ValueError) as e:
        raise SbomError("cannot read %s: %s" % (path, e)) from e
    if not isinstance(data, dict):
        raise SbomError("%s does not hold a JSON object" % path)
    return data


def read_text(path):
    try:
        with open(path, encoding="utf-8") as f:
            return f.read()
    except (OSError, ValueError) as e:
        raise SbomError("cannot read %s: %s" % (path, e)) from e


def file_digest(path):
    try:
        with open(path, "rb") as f:
            return hashlib.file_digest(f, "sha256").hexdigest()
    except OSError as e:
        raise SbomError("cannot read %s: %s" % (path, e)) from e


def ecosystem(component):
    """Return "go", "npm" or None for a component, from its package URL."""
    for name, prefix in PURL_PREFIX.items():
        if component.get("purl", "").startswith(prefix):
            return name
    return None


def key(component):
    return component.get("name"), component.get("version")


def label(component):
    return "%s@%s" % (component.get("name") or "<no name>", component.get("version") or "<no version>")


def has_licence(component):
    """Report whether the component states a licence, in any CycloneDX form."""
    for entry in component.get("licenses") or []:
        licence = entry.get("license") or {}
        if entry.get("expression") or licence.get("id") or licence.get("name"):
            return True
    return False


# --- npm -------------------------------------------------------------------


def shipped_npm(lock):
    """Return {install path: lockfile entry} for each package the bundle ships.

    A package ships unless the lockfile marks it `dev`. The packages the bundle
    imports directly must be root dependencies: as dev dependencies they, and
    whatever only they need, would be marked `dev` and left out.
    """
    packages = lock.get("packages")
    if not isinstance(packages, dict) or "" not in packages:
        raise SbomError("the lockfile has no packages map with a root entry (lockfileVersion 3 expected)")
    direct = packages[""].get("dependencies") or {}
    missing = [n for n in BUNDLED_DIRECT if n not in direct]
    if missing:
        raise SbomError("%s: in the bundle, but not in the lockfile's root dependencies" % n for n in missing)
    return {path: entry for path, entry in packages.items() if path and not entry.get("dev")}


def npm_key(path, entry):
    return entry.get("name") or path.rpartition("node_modules/")[2], entry.get("version")


def check_npm_licences(shipped, frontend):
    """Fail when a lockfile licence differs from the installed package.json's."""
    problems = []
    for path, entry in sorted(shipped.items()):
        installed = load(os.path.join(frontend, path, "package.json")).get("license")
        if isinstance(installed, dict):  # the form npm used before SPDX ids
            installed = installed.get("type")
        if installed != entry.get("license"):
            problems.append("%s: the lockfile says licence %s, the installed package.json %s"
                            % (path, entry.get("license"), installed))
    if problems:
        raise SbomError(problems)


# --- licences ---------------------------------------------------------------


def parse_overrides(text, name="build/sbom-licences"):
    """Parse `ecosystem | name | version | SPDX id | where stated` lines.

    `std` takes the version `*`: it follows the go line of go.mod. Every other
    line binds one version, so a bump asks for the licence to be read again.
    """
    lines, problems = [], []
    for number, raw in enumerate(text.splitlines(), 1):
        if not raw.strip() or raw.lstrip().startswith("#"):
            continue
        fields = [f.strip() for f in raw.split("|")]
        where = "%s:%d" % (name, number)
        if len(fields) != 5 or not all(fields):
            problems.append("%s: want `ecosystem | name | version | SPDX id | where the licence is stated`" % where)
            continue
        eco, package, version, spdx, _ = fields
        if eco not in PURL_PREFIX:
            problems.append("%s: unknown ecosystem %s" % (where, eco))
        elif (version == "*") != ((eco, package) == ("go", "std")):
            problems.append("%s: %s must name %s" % (where, package,
                                                     "the version *" if package == "std" else "one version"))
        else:
            lines.append({"where": where, "ecosystem": eco, "name": package, "version": version, "spdx": spdx})
    if problems:
        raise SbomError(problems)
    return lines


def apply_overrides(components, overrides):
    """Give each component that has no licence the one its line states.

    A line that supplies nothing fails: the package is gone, moved to another
    version, or has a licence the tool can read.
    """
    unused = []
    for line in overrides:
        used = False
        for c in components:
            if (ecosystem(c) == line["ecosystem"] and c.get("name") == line["name"]
                    and line["version"] in ("*", c.get("version")) and not has_licence(c)):
                spdx = line["spdx"]
                c["licenses"] = [{"expression": spdx} if " " in spdx else {"license": {"id": spdx}}]
                used = True
        if not used:
            unused.append("%s: unused: no %s component %s@%s without a licence"
                          % (line["where"], line["ecosystem"], line["name"], line["version"]))
    if unused:
        raise SbomError(unused)


def copy_licences(components, source):
    """Copy licences from source to components with the same module and version."""
    known = {key(c): c["licenses"] for c in source if has_licence(c)}
    for c in components:
        if not has_licence(c) and key(c) in known:
            c["licenses"] = copy.deepcopy(known[key(c)])


# --- one file -----------------------------------------------------------------


def merge(go, npm, shipped):
    """Return the Go SBOM with the shipped npm packages as components.

    npm's own filter, --omit dev, also leaves out a shipped package that a dev
    tool depends on (npm 11.21.3), so npm.json lists every package and the
    lockfile decides which ones ship.
    """
    wanted = {npm_key(path, entry) for path, entry in shipped.items()}
    main = go["metadata"]["component"]["bom-ref"]
    npm_root = npm["metadata"]["component"]["bom-ref"]

    components = {}
    for c in go.get("components", []) + [c for c in npm.get("components", []) if key(c) in wanted]:
        components.setdefault(c["bom-ref"], copy.deepcopy(c))

    edges = {ref: set() for ref in [main, *components]}
    for d in go.get("dependencies", []) + npm.get("dependencies", []):
        # The dashboard is part of the main component, so what it depends on
        # is what the main component depends on.
        ref = main if d["ref"] == npm_root else d["ref"]
        if ref in edges:
            edges[ref].update(t for t in d.get("dependsOn", []) if t in components)

    # cyclonedx-gomod calls the main component's dependencies complete. They
    # are not: a cgo binary also loads C libraries, which nothing here sees.
    compositions = copy.deepcopy(go.get("compositions", []))
    for c in compositions:
        if c.get("aggregate") == "complete":
            c["aggregate"] = "incomplete"

    metadata = copy.deepcopy(go["metadata"])
    metadata.pop("timestamp", None)
    metadata["tools"] = metadata.get("tools", []) + copy.deepcopy(npm["metadata"].get("tools", []))
    bom = {
        "$schema": SCHEMA,
        "bomFormat": "CycloneDX",
        "specVersion": SPEC_VERSION,
        "version": 1,
        "metadata": metadata,
        "components": [components[ref] for ref in sorted(components)],
        "dependencies": [{"ref": ref, "dependsOn": sorted(edges[ref])} for ref in sorted(edges)],
    }
    if compositions:
        bom["compositions"] = compositions
    return bom


def serial(identity):
    """Return the serial number of the file for a digest or a commit."""
    return "urn:uuid:%s" % uuid.uuid5(uuid.NAMESPACE_URL, "https://github.com/jeremyhahn/go-sysmon/sbom/" + identity)


def identify(bom, version, digest=None, commit=None):
    """Name the artifact in the main component: version, and digest or commit."""
    main = bom["metadata"]["component"]
    old, tool_version = main["bom-ref"], main.get("version") or ""
    # The tool's version is a pseudo-version unless the checkout has the tag.
    # Its package URL and reference carry it too.
    for field in ("bom-ref", "purl"):
        main[field] = main[field].replace("@" + tool_version, "@" + version, 1)
    main["version"] = version
    for d in bom["dependencies"]:
        d["ref"] = main["bom-ref"] if d["ref"] == old else d["ref"]
    bom["dependencies"].sort(key=lambda d: d["ref"])
    for c in bom.get("compositions", []):
        c["dependencies"] = [main["bom-ref"] if r == old else r for r in c.get("dependencies", [])]
    if digest:
        main["hashes"] = [{"alg": "SHA-256", "content": digest}]
    if commit:
        main["properties"] = [{"name": COMMIT_PROPERTY, "value": commit}]
    bom["serialNumber"] = serial(digest or commit)


# --- checks -------------------------------------------------------------------


def parse_go_version(text):
    """Return the Go version and the {(path, version)} of `go version -m`.

    A replaced module is recorded as its replacement, which is what the binary
    was built from and what cyclonedx-gomod lists.
    """
    lines = text.splitlines()
    head = lines[0].rpartition(": ")[2].split() if lines else []
    if not head or not head[0].startswith("go"):
        raise SbomError("go version -m: no Go version on the first line")
    modules = []
    for line in lines[1:]:
        fields = line.split("\t")
        if len(fields) >= 4 and fields[1] == "dep":
            modules.append((fields[2], fields[3]))
        elif len(fields) >= 4 and fields[1] == "=>" and modules:
            modules[-1] = (fields[2], fields[3])
    return head[0], set(modules)


def check_modules(bom, text):
    """Fail unless the Go components are exactly the modules the binary records."""
    go_version, recorded = parse_go_version(text)
    listed = {key(c) for c in bom["components"] if ecosystem(c) == "go"}
    std = {k for k in listed if k[0] == "std"}
    problems = ["%s@%s: in the binary, not in its SBOM" % k for k in sorted(recorded - listed)]
    problems += ["%s@%s: in the SBOM, not in the binary" % k for k in sorted(listed - std - recorded)]
    if std != {("std", go_version)}:
        problems.append("std: the SBOM says %s, the binary was built with %s"
                        % (", ".join(v for _, v in sorted(std)) or "nothing", go_version))
    if problems:
        raise SbomError(problems)


def check_shipped(bom, shipped):
    """Fail unless the npm components are exactly the packages that ship."""
    listed = {key(c) for c in bom["components"] if ecosystem(c) == "npm"}
    wanted = {npm_key(path, entry) for path, entry in shipped.items()}
    problems = ["%s@%s: ships in the bundle, not in the SBOM" % k for k in sorted(wanted - listed)]
    problems += ["%s@%s: in the SBOM, does not ship in the bundle" % k for k in sorted(listed - wanted)]
    if problems:
        raise SbomError(problems)


def validate(bom, digest=None, commit=None):
    """Check the structure of a finished file and the artifact it names."""
    problems = []

    def want(ok, problem):
        if not ok:
            problems.append(problem)

    want(bom.get("bomFormat") == "CycloneDX", "bomFormat is not CycloneDX")
    want(bom.get("specVersion") == SPEC_VERSION, "specVersion is not %s" % SPEC_VERSION)
    want(bom.get("version") == 1, "version is not 1")
    want(digest or commit, "no digest or commit to check the file against")
    want(bom.get("serialNumber") == serial(digest or commit or ""), "the serial number is not the artifact's")

    metadata = bom.get("metadata") or {}
    main = metadata.get("component") or {}
    want("timestamp" not in metadata, "metadata has a timestamp, so the output is not stable")
    want(main.get("name") and main.get("version") and main.get("bom-ref"),
         "the main component lacks a name, version or bom-ref")
    want(has_licence(main), "the main component has no licence")
    if digest:
        want({"alg": "SHA-256", "content": digest} in main.get("hashes", []),
             "the main component does not name the binary's SHA-256 %s" % digest)
        read = [p.get("value") for p in metadata.get("properties", []) if p.get("name") == TOOL_DIGEST_PROPERTY]
        want(read == [digest], "cyclonedx-gomod read another binary: SHA-256 %s, want %s" % (read, digest))
    if commit:
        want({"name": COMMIT_PROPERTY, "value": commit} in main.get("properties", []),
             "the main component does not name the commit %s" % commit)

    refs = {main.get("bom-ref")}
    want(bom.get("components"), "no components")
    for c in bom.get("components") or []:
        want(c.get("type") and c.get("name"), "%s: no type or name" % label(c))
        want(ecosystem(c), "%s: no Go or npm package URL" % label(c))
        # (devel) is what Go records for a module replaced by a directory.
        want(c.get("version") not in (None, "", "(devel)"), "%s: no version" % label(c))
        want(has_licence(c), "%s: no licence; read it and add a line to build/sbom-licences" % label(c))
        want(c.get("bom-ref") and c["bom-ref"] not in refs, "%s: bom-ref missing or repeated" % label(c))
        refs.add(c.get("bom-ref"))
    for d in bom.get("dependencies", []):
        for ref in [d.get("ref"), *d.get("dependsOn", [])]:
            want(ref in refs, "dependencies names %s, which is no component" % ref)
    if problems:
        raise SbomError(problems)


# --- command line ---------------------------------------------------------------


def render(bom):
    return json.dumps(bom, indent=2, sort_keys=True, ensure_ascii=False) + "\n"


def build(mod, npm, lock, overrides, version, commit, binaries):
    """Return {file name: SBOM}, checked, for the module and each binary.

    binaries is a list of (name, SHA-256, `bin` SBOM, `go version -m` text).
    The overrides go on the module's and the shipped npm components, which hold
    every binary's, so a line that only one binary needs is not unused in
    another. A line for an npm package that does not ship is unused.
    """
    shipped = shipped_npm(lock)
    mod, npm = copy.deepcopy(mod), copy.deepcopy(npm)
    wanted = {npm_key(path, entry) for path, entry in shipped.items()}
    source = mod.get("components", []) + [c for c in npm.get("components", []) if key(c) in wanted]
    apply_overrides(source, overrides)

    files = {}

    def add(name, go, text=None, **identity):
        file_name = name + ".cdx.json"
        if file_name in files:
            raise SbomError("two artifacts are named %s" % name)
        bom = merge(go, npm, shipped)
        copy_licences(bom["components"], source)
        main = bom["metadata"]["component"]
        if not has_licence(main) and main.get("name") == mod["metadata"]["component"].get("name"):
            main["licenses"] = copy.deepcopy(mod["metadata"]["component"].get("licenses", []))
        identify(bom, version, **identity)
        try:
            if text is not None:
                check_modules(bom, text)
            check_shipped(bom, shipped)
            validate(bom, **identity)
        except SbomError as e:
            raise SbomError("%s: %s" % (file_name, p) for p in e.problems) from e
        files[file_name] = bom

    for name, digest, go, text in binaries:
        add(name, go, text, digest=digest)
    add("go-sysmon-" + version.removeprefix("v"), mod, commit=commit)
    return files


def run_merge(args):
    lock = load(os.path.join(args.frontend, "package-lock.json"))
    check_npm_licences(shipped_npm(lock), args.frontend)
    binaries = []
    for path in args.binaries:
        name = os.path.basename(path)
        part = os.path.join(args.parts, name)
        binaries.append((name, file_digest(path), load(part + ".json"), read_text(part + ".txt")))
    files = build(
        load(os.path.join(args.parts, "mod.json")), load(os.path.join(args.parts, "npm.json")), lock,
        parse_overrides(read_text(args.overrides), args.overrides), args.version, args.commit, binaries)
    os.makedirs(args.out, exist_ok=True)
    for name, bom in files.items():
        path = os.path.join(args.out, name)
        with open(path, "w", encoding="utf-8") as f:
            f.write(render(bom))
        print("sbom: %s: %d components" % (path, len(bom["components"])))


def main(argv):
    parser = argparse.ArgumentParser(prog="sbom.py")
    merge_args = parser.add_subparsers(required=True).add_parser("merge")
    merge_args.set_defaults(run=run_merge)
    merge_args.add_argument("--parts", required=True, help="directory of the tools' output")
    merge_args.add_argument("--frontend", required=True, help="directory of package-lock.json and node_modules")
    merge_args.add_argument("--overrides", required=True, help="the licence lines, build/sbom-licences")
    merge_args.add_argument("--version", required=True, help="version of the artifacts, with its v")
    merge_args.add_argument("--commit", required=True, help="commit the module file describes")
    merge_args.add_argument("--out", required=True, help="directory the SBOMs are written to")
    merge_args.add_argument("binaries", nargs="+", metavar="BINARY")
    args = parser.parse_args(argv[1:])
    try:
        args.run(args)
    except SbomError as e:
        for problem in e.problems:
            print("sbom: %s" % problem, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

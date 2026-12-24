# Releasing go-sysmon

> **Status: NORMATIVE** · Scope: publishing a go-sysmon release · Last verified: 2026-12-24
> Conflicts with this document are defects. Fix them here first.

A release is a pull request that raises `VERSION` and assembles the changelog.
Merge it, and once CI is green on `main` the commit is tagged and the release is
published. Merge nothing else until the tag exists
([why](#hold-other-merges-until-the-tag-exists)).

## Before you start

- A clone of the repository with `main` and its tags up to date
  (`git fetch --tags origin`)
- `make`, for the changelog targets
- The [GitHub CLI](https://cli.github.com/) (`gh`), for the commands below that
  look at or start a workflow

## Record a change

Each change waits for the next release as a fragment: a file
`changelog.d/<feature>.md`, named after the feature's row in the
[specification](../SPEC.md). A later change to the same feature extends that
file. A fragment holds only the Keep a Changelog subsections it needs, with no
version heading:

```markdown
### Fixed

- **What was wrong, in one sentence.** What happens now, and anything the
  reader has to do.
```

A breaking change links [Upgrading](../README.md#upgrading).

## Prepare the release

### Choose the version

A release tag is `vX.Y.Z`, `vX.Y.Z-alpha` or `vX.Y.Z-rc.N`, with `N` from 1. No
other form is accepted. `VERSION` holds the same text without the `v`, on one
line.

The new version must be higher than the current `VERSION` and every existing
`v*` tag. Check that before you change `VERSION`:

```bash
sh scripts/release-version-check.sh vX.Y.Z-alpha
```

### Assemble the changelog and set VERSION

On a branch from `main`:

```bash
make changelog-assemble RELEASE=vX.Y.Z-alpha
printf 'X.Y.Z-alpha\n' > VERSION
make check-changelog RELEASE=vX.Y.Z-alpha
```

`make changelog-assemble` writes a new section, dated today in UTC, above the
newest one in `CHANGELOG.md`, then deletes the fragments. It copies them whole,
in file name order, so a subsection such as `### Fixed` appears once for each
fragment that has it. Read the result and merge the repeated subsections by
hand. The target stops if there are no fragments, or if `CHANGELOG.md` already
has a section for that version.

`make check-changelog` passes when `VERSION` matches the tag, `changelog.d/`
holds no fragments, and `CHANGELOG.md` has a section for the version.

Commit `VERSION`, `CHANGELOG.md` and the deleted fragments together, and open
the pull request.

## Merge and let it release

When CI finishes green for the merge on `main`, `auto-release.yml`:

1. Reads `VERSION` at that commit. If `v$VERSION` is already a tag, it stops
   and publishes nothing. This is what happens after an ordinary merge.
2. Stops if the commit is no longer the newest one on `main`.
3. Runs `make check-changelog`.
4. Checks that the version is higher than `VERSION` in the commit before it and
   every `v*` tag.
5. Tags the commit and runs `release.yml` for that tag.

### Hold other merges until the tag exists

Merge nothing between the release pull request and its tag. If another commit
lands first:

- The release commit is no longer the newest on `main`, so step 2 skips it.
- The newer commit has the same `VERSION` as the commit before it, so step 4
  refuses it. If it also adds a fragment, step 3 refuses it first.

Neither commit is tagged, and you have to
[push the tag by hand](#release-by-pushing-a-tag). Once the tag exists you can
merge again: the release is built from the tagged commit, not from the tip of
`main`.

## Release by pushing a tag

Pushing a `v*` tag starts `release.yml` directly. Tag a commit on `main` whose
`VERSION` and changelog are ready for that version, which is normally the merge
commit of the release pull request:

```bash
git fetch --tags origin
git tag -a vX.Y.Z-alpha -m "go-sysmon vX.Y.Z-alpha" <commit>
git push origin vX.Y.Z-alpha
```

This path does not check that the version is higher than earlier ones, and does
not wait for CI on `main`. Confirm that CI is green on the commit before you
tag it.

## What gets published

`release.yml` first verifies the tag: `make check-changelog` must pass, the
commit must be on `main`, and `make ci-fast` must pass. Nothing is published
before that. It then builds that commit natively for `amd64` and `arm64` and
publishes:

| What | Name |
|---|---|
| Server binary, for each architecture | `sysmon-server-X.Y.Z-linux-<arch>` |
| Desktop binary, for each architecture | `sysmon-X.Y.Z-linux-<arch>` |
| Checksum of each binary | The binary's name with `.sha256` |
| GitHub release holding those files | `go-sysmon vX.Y.Z` |
| Container image for both architectures | `ghcr.io/jeremyhahn/go-sysmon:X.Y.Z` |

`X.Y.Z` includes the `-alpha` or `-rc.N` suffix when there is one. The image tag
has no `v`.

The release notes are installation instructions followed by the notes GitHub
generates. They do not include the `CHANGELOG.md` section.

Before 1.0, every release also moves the image's `:latest` and can become
GitHub's Latest release, `-alpha` included. From 1.0 on, only a plain `vX.Y.Z`
does, and the others are marked as pre-releases.

## Check that it happened

A green **Auto Release** run does not prove a release, because a run that finds
nothing to release is green too. Look for the release and the image:

```bash
gh release view vX.Y.Z-alpha
docker buildx imagetools inspect ghcr.io/jeremyhahn/go-sysmon:X.Y.Z-alpha
```

The release should list eight files, and the image both `linux/amd64` and
`linux/arm64`.

To follow a release while it runs:

```bash
gh run list --workflow auto-release.yml   # after a merge
gh run list --workflow release.yml        # after a pushed tag or a manual start
```

After a merge, the release jobs are part of the **Auto Release** run. They do
not appear as a separate **Release** run.

## When it did not release

First see whether the tag exists:

```bash
git ls-remote --tags origin vX.Y.Z-alpha
```

### There is no tag

Open the CI run for the release commit, then the **Auto Release** run that
followed it.

| What you see | What to do |
|---|---|
| CI failed, and a re-run can fix it | Re-run the failed CI jobs. A green result starts Auto Release again. Hold other merges until then. |
| CI failed, and the code needs a fix | Merge the fix without a changelog fragment, adding its entry to the new `CHANGELOG.md` section by hand. When CI is green, [tag the fixed commit by hand](#release-by-pushing-a-tag). Step 4 refuses to tag it for you. |
| `... is no longer main's tip; the newer commit decides.` | Another merge landed first. [Tag the release commit by hand](#release-by-pushing-a-tag). |
| `VERSION is not exactly ...`, `changelog.d still holds unassembled fragments` or `CHANGELOG.md has no ... section heading` | Correct it in a pull request. When CI is green, [tag the corrected commit by hand](#release-by-pushing-a-tag). |
| `... is not greater than:` listing only `VERSION`, with the same version | The commit before this one already had this `VERSION`. [Tag the release commit by hand](#release-by-pushing-a-tag). |
| `... is not greater than:` listing a higher version | The version is too low. Choose a higher one in a new pull request, and rename the `CHANGELOG.md` section to match. |

### The tag exists, but the release or the image is missing

Open the run and find the job that failed.

- **A temporary failure**, such as a download that timed out: start the release
  again for the same tag.

  ```bash
  gh workflow run release.yml -f version=vX.Y.Z-alpha
  ```

  Re-running every job of the **Auto Release** run does not help: it finds the
  tag and stops.
- **`... is not on main`, or a changelog error, after you pushed a tag by hand**:
  nothing was published. Delete the tag, correct the problem on `main`, and tag
  the right commit.
- **A fault in the tagged code**: fix it and release a higher version. Do not
  move the tag. The image is published separately from the GitHub release, so it
  can already be out when the release is missing.

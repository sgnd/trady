# Contributing

Thank you for helping. Please write issues, pull requests and docs in English.

Trady is open source under the [AGPL-3.0](LICENSE), and is also sold under a
[commercial license](COMMERCIAL_LICENSE.md). Before your first pull request
is merged, please sign the [Contributor License Agreement](CLA.md): type its
sentence in the pull request description (every commit author signs), and a
check looks for it. You
keep the copyright of what you wrote.

Trady is a local-first command line for turning long recordings into short
captioned clips. It follows the same architecture ideas as
[Komando](https://github.com/sgnd/komando): one static binary, a sealed
local store, safe by default, for people and AI agents.

## Report a bug or suggest a feature

Open an issue on [github.com/sgnd/trady](https://github.com/sgnd/trady).
For a security problem, see [SECURITY.md](SECURITY.md) instead.

## Build and test

You need [Go](https://go.dev/dl/) (the version in [`go.mod`](go.mod) or newer),
`make` and `git`.

```bash
make build    # compile ./bin/trady
make test     # unit tests
```

`make help` lists everything.

## Mutation testing

Before a tag, the changed lines of the changed files (Go files changed
since the last release) go through mutation testing: the code is changed in small ways, and the tests must
fail on each change. It runs outside public CI, because its report lists
the changes no test caught. A change that no test catches gets its test
before the tag.

## Before you add something

- It fits local media / clip work, or the shared foundation (store, output).
- It works as a command for a person and for an AI agent: no prompt an agent can meet.
- Prefer no new dependency; if needed, keep it small and permissively licensed (MIT/BSD/Apache). Pure Go (`CGO_ENABLED=0`).

## Changelog

A change people notice gets a line under `[Unreleased]` in
[CHANGELOG.md](CHANGELOG.md), in the same pull request. Cutting a release
renames that heading to `## vX.Y.Z - YYYY-MM-DD`; `release.yml` writes the
release notes from the section with that heading and fails when it is
missing or empty. The notes always end with a line that starts
`Rollback:`: for a release it names the release before it in git
(`TRADY_VERSION=<that tag>`, or "none" for the first), for a pre-release
it says to install the latest release. Do not write that line in the
changelog.

Before it builds anything, `release.yml` refuses:

- a tag that is not `vX.Y.Z` or `vX.Y.Z-<pre>` (numbers without a leading
  zero; `<pre>` is dot-separated letters, digits and hyphens);
- a tag whose commit is not on `main`.

Before a tag, check the yt-dlp floor (`link.Floor` in `internal/link`)
against yt-dlp's published security advisories and release notes: when a
newer advisory touches the call Trady makes, raise the floor and its reason
in `docs/features/links.md` in the same pull request.

Releases are immutable: once published, a release's files and tag cannot
change, so a wrong release is fixed by a new version. `release.yml` uploads
the release as a draft and publishes it only when the draft holds every file
of `dist/` with the same size and SHA-256. A draft left by a failed run is removed by
hand before the job runs again. On the highest version the job then
writes the Homebrew formula and the Scoop manifest (see "The Homebrew
formula" and "The Scoop manifest").

To test the release path before a version, push a pre-release tag: a tag
with a hyphen, such as `v1.0.0-rc.1`. `release.yml` takes its notes from the
`[Unreleased]` section, so no heading is renamed, and publishes it marked as
a pre-release and never as the latest release. Its notes give the install
line for that tag. `install.sh` reads the latest
release from GitHub, which skips pre-releases, so a pre-release reaches only
someone who asks for it with `TRADY_VERSION=v1.0.0-rc.1`. It is immutable
like any release: a second test takes the next number (`v1.0.0-rc.2`).

## Make a release

A tag waits until these checks are green on the commit it tags:

1. **CI** ([`ci.yml`](.github/workflows/ci.yml)): lint, unit tests, the
   transcription run, the build on every platform, the Windows run and the security
   checks. `release.yml` runs it again before it builds.
2. **Budgets** ([`budgets.yml`](.github/workflows/budgets.yml)): the
   linux/amd64 release binary stays under its size limit, and
   `trady version` starts under its time limit. The limits and how they
   were chosen are written in the workflow; raise one only in its own
   pull request that says why.
3. **Install check** ([`install-check.yml`](.github/workflows/install-check.yml)):
   push a pre-release tag first (see below). When its release is
   published, the check installs it with `install.sh` on Linux and macOS
   and from the zip on Windows, runs `trady version` and
   `trady doctor -o json`, then installs the release before it with
   `TRADY_VERSION` to prove the rollback. It runs again after the release
   itself, and by hand from the Actions tab for any tag.
4. **Mutation testing** (see "Mutation testing"): every change on the
   changed lines of the changed files is caught.

## The Homebrew formula

For maintainers. `brew install sgnd/tap/trady` reads `Formula/trady.rb` in
[sgnd/homebrew-tap](https://github.com/sgnd/homebrew-tap). The
[release workflow](.github/workflows/release.yml) writes that file on
every tag that is the highest version (never a pre-release), with
[`scripts/homebrew-formula.sh`](scripts/homebrew-formula.sh) and the
`checksums.txt` it has just built. Before it pushes, it runs
[`scripts/homebrew-tap-check.sh`](scripts/homebrew-tap-check.sh), the
same commands as the tap's own Formulae check (valid Ruby, only release
archives of `sgnd/trady`, one SHA-256 per url); a formula that fails is
not pushed. When the tap's check changes, change that script with it.

The push uses a deploy key that can write to the tap only. Its private
half is the secret `HOMEBREW_TAP_DEPLOY_KEY` of the environment
`release`. Nobody edits the formula by hand. The workflow tries the clone
and the push three times, each from a fresh clone; when all three fail,
the release is out but the formula is not. The Scoop manifest has its
own step, which runs whether this one passed or failed, so check it on
its own. Then, in a clone of
sgnd/homebrew-tap, write the formula with
`scripts/homebrew-formula.sh vX.Y.Z checksums.txt >Formula/trady.rb` from
that release's `checksums.txt` and open a pull request on the tap, where
its own check runs. Push release tags one at a time: two Trady release runs never
overlap, but GitHub keeps only one waiting run. To make a new key:
`ssh-keygen -t ed25519 -N "" -f KEY`, add `KEY.pub` as a deploy key with
write access on the tap, store `KEY` with
`gh secret set HOMEBREW_TAP_DEPLOY_KEY --repo sgnd/trady --env release < KEY`,
then delete both files.

## The Scoop manifest

For maintainers. `scoop install sgnd/trady` reads `bucket/trady.json`
in [sgnd/scoop-bucket](https://github.com/sgnd/scoop-bucket). The
[release workflow](.github/workflows/release.yml) writes that file on
every tag that is the highest version (never a pre-release), right after
the Homebrew formula, with [`scripts/scoop-manifest.sh`](scripts/scoop-manifest.sh)
and the `checksums.txt` it has just built. Before it pushes, it runs
[`scripts/scoop-bucket-check.sh`](scripts/scoop-bucket-check.sh), the
same commands as the bucket's own Manifests check without the install
(valid JSON with only the keys the check allows, so no install script
and no dependency, only release archives of `sgnd/trady` at the
manifest's version, one url and one SHA-256 in each architecture); a
manifest that fails is not pushed. The bucket's check then
installs it with Scoop on Windows and runs `trady version`. When the
bucket's check changes, change that script with it.

The push uses a deploy key that can write to the bucket only. Its private
half is the secret `SCOOP_BUCKET_DEPLOY_KEY` of the environment
`release`. Nobody edits the manifest by hand. The workflow tries the clone
and the push three times, each from a fresh clone; when all three fail,
the release is out but the manifest is not. The Homebrew formula has its
own step, which runs before this one, and this step runs whether that
one passed or failed, so check the formula on its own. Then, in a
clone of sgnd/scoop-bucket, write the manifest with
`scripts/scoop-manifest.sh vX.Y.Z checksums.txt >bucket/trady.json`
from that release's `checksums.txt` and open a pull request on the
bucket, where its own check runs. To make a new key: `ssh-keygen -t ed25519 -N "" -f KEY`,
add `KEY.pub` as a deploy key with write access on the bucket, store `KEY`
with `gh secret set SCOOP_BUCKET_DEPLOY_KEY --repo sgnd/trady --env release < KEY`,
then delete both files.

## Merging outside pull requests

For maintainers. When a co-author signs by a comment, re-run the CLA check
on the pull request: it runs on pull request events, not on comments.
GitHub maps a commit to a login by its email, which it does not verify; the
person who opened the pull request must still sign, so nothing unsigned is
merged.

Squash-merge a pull request from outside, and add one trailer per signer to
the merge commit, so git keeps the CLA record:

```
CLA-Signed-By: <login> (#<number>, <YYYY-MM-DD>)
```

Never delete the `cla-signatures` branch: it holds the signatures given to
the old bot before 2026-11-23.

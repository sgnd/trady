# Contributing

Thank you for helping. Please write issues, pull requests and docs in English.

trady is open source under the [AGPL-3.0](LICENSE), and is also sold under a
[commercial license](COMMERCIAL-LICENSE.md). Before your first pull request
is merged, please sign the [Contributor License Agreement](CLA.md): type its
sentence in the pull request description (every commit author signs), and a
check looks for it. You
keep the copyright of what you wrote.

trady is a local-first command line for turning long recordings into short
captioned clips. It follows the same architecture ideas as
[komando](https://github.com/sgnd/komando): one static binary, a sealed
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

Releases are immutable: once published, a release's files and tag cannot
change, so a wrong release is fixed by a new version. `release.yml` uploads
the release as a draft and publishes it only when the draft holds every file
of `dist/` with the same size and SHA-256. A draft left by a failed run is removed by
hand before the job runs again.

To test the release path before a version, push a pre-release tag: a tag
with a hyphen, such as `v1.0.0-rc.1`. `release.yml` takes its notes from the
`[Unreleased]` section, so no heading is renamed, and publishes it marked as
a pre-release and never as the latest release. Its notes give the install
line for that tag. `install.sh` reads the latest
release from GitHub, which skips pre-releases, so a pre-release reaches only
someone who asks for it with `TRADY_VERSION=v1.0.0-rc.1`. It is immutable
like any release: a second test takes the next number (`v1.0.0-rc.2`).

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

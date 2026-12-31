# Install

## install.sh (macOS, Linux)

```bash
curl --proto '=https' --tlsv1.2 -fsSL https://raw.githubusercontent.com/sgnd/trady/main/install.sh | sh
```

| Setting | What it does |
|---|---|
| `TRADY_VERSION=vX.Y.Z` | Installs that release instead of the newest |
| `TRADY_INSTALL_DIR=DIR` | Installs into DIR instead of `/usr/local/bin` or `~/.local/bin` |

The script downloads the archive and the release's `checksums.txt`, and
installs nothing when the sha256 does not match. When GitHub gives it no
release, it says so and shows how to build from source.

Each archive also carries build provenance. Check a download with:

```bash
gh attestation verify trady_linux_amd64.tar.gz --repo sgnd/trady
```

## Homebrew (macOS, Linux)

```bash
brew install sgnd/tap/trady
brew upgrade trady
```

The formula in [sgnd/homebrew-tap](https://github.com/sgnd/homebrew-tap)
installs the same archive as install.sh and checks it against the SHA-256
from the release's `checksums.txt`. It follows the newest release.

## Scoop (Windows)

```powershell
scoop bucket add sgnd https://github.com/sgnd/scoop-bucket
scoop install sgnd/trady
```

The manifest in [sgnd/scoop-bucket](https://github.com/sgnd/scoop-bucket)
installs `trady_windows_amd64.zip` or `trady_windows_arm64.zip`, as your
CPU needs, and checks it against the SHA-256 from the release's
`checksums.txt`. It follows the newest release: update with `scoop update`,
then `scoop update trady`. The bucket's check installs it with Scoop on
Windows and runs it.

## Windows, by hand

Download `trady_windows_amd64.zip` (or `arm64`) from
[Releases](https://github.com/sgnd/trady/releases), check it against
`checksums.txt`, and put `trady.exe` in a folder on your `PATH`.

## macOS or Linux, by hand

Without Homebrew and without the script, download the archive from
[Releases](https://github.com/sgnd/trady/releases):
`trady_darwin_arm64.tar.gz` (Mac with Apple silicon),
`trady_darwin_amd64.tar.gz` (Mac with Intel), `trady_linux_amd64.tar.gz`
or `trady_linux_arm64.tar.gz`, and `checksums.txt`. Then, in the folder
you downloaded to (with your archive's name in place of
`trady_darwin_arm64.tar.gz`):

```bash
grep ' trady_darwin_arm64.tar.gz$' checksums.txt | shasum -a 256 -c
tar -xzf trady_darwin_arm64.tar.gz ./trady
xattr -d com.apple.quarantine trady   # macOS, when a browser downloaded it
mkdir -p ~/.local/bin && mv trady ~/.local/bin/
trady version
```

When the `shasum` line does not print `OK`, stop: the download is not the
release's, so delete it and download it again.

The macOS build is not notarized, so macOS blocks a file that a browser
downloaded until the `xattr` line removes its quarantine mark. A file that
curl downloaded has no such mark, so `xattr` then says there is none. Put
`~/.local/bin` on your `PATH` when `trady version` is not found.

## go install

With Go (the version in [go.mod](../../go.mod), or one that can fetch it):

```bash
go install github.com/sgnd/trady/cmd/trady@latest
```

Put `@vX.Y.Z` in place of `@latest` for one release. Go builds Trady from
source and puts it in `$(go env GOPATH)/bin`, or in `GOBIN` when that is
set: that folder has to be on your `PATH`. Run the line again to update.

Go checks the source against its public checksum database. It does not
check a release's `checksums.txt`, and the program it builds has no build
provenance, so the release files (install.sh, Homebrew, Scoop or by hand)
stay the recommended way.

## From source

```bash
git clone https://github.com/sgnd/trady.git
cd trady
make build
./bin/trady version
```

## Uninstall

Removing the store deletes your records: the list of recordings, their
transcripts, moments and clip records, your settings, the models, and the
clips under `~/.trady/exports` (where `clip create` writes without
`--to`). Your recordings and the clips you cut into a folder of your own
stay. Copy what you want to keep first.

1. Remove the program: `brew uninstall trady`, `scoop uninstall trady`,
   or delete the `trady` file that install.sh put in `/usr/local/bin`,
   `~/.local/bin` or `TRADY_INSTALL_DIR`, or that `go install` put in
   `$(go env GOPATH)/bin`.
2. Remove the store: `rm -rf ~/.trady`, or the folder `TRADY_HOME` names.
   With `TRADY_KEYCHAIN=off` the store key is `store.key` in that folder,
   so this removes it too; with `TRADY_VAULT_PASS` the key is your
   passphrase.
3. On macOS, remove the store key from the Keychain. Its service is
   `trady vault` and 12 letters and digits, one per `TRADY_HOME`. See it
   with `security find-generic-password -a trady`, in the line
   `"svce"<blob>="trady vault ..."`, then remove that item by its name:
   `security delete-generic-password -a trady -s "trady vault <letters>"`.
   Repeat for each other `TRADY_HOME` you used, until the find says the
   item could not be found.
4. Remove the agent skill. `trady agent skill install` writes
   `~/.claude/skills/trady/SKILL.md` and `~/.agents/skills/trady/SKILL.md`,
   and `~/.kiro/skills/trady/SKILL.md` when there is a `~/.kiro` folder;
   with `--project` it writes `.claude/skills/trady/SKILL.md` and
   `.agents/skills/trady/SKILL.md` in that project, and
   `.kiro/skills/trady/SKILL.md` when it has a `.kiro` folder. Remove each `trady`
   folder, with any `SKILL.md.bak` in it. If you added Trady to an MCP
   client, remove it there ([mcp.md](mcp.md)), such as
   `claude mcp remove trady`.

## Make a release (maintainers)

1. Rename the `## [Unreleased]` heading in CHANGELOG.md to `## vX.Y.Z - YYYY-MM-DD`.
2. Push the tag `vX.Y.Z`.
3. `.github/workflows/release.yml` runs every check. Before it builds the
   release archives, it refuses a tag that is not `vX.Y.Z` or `vX.Y.Z-<pre>`, or
   whose commit is not on `main`. Then it builds `make dist`, records
   build provenance and publishes the release with those notes. On the highest version it then
   pushes the Homebrew formula and the Scoop manifest; see
   [CONTRIBUTING.md](../../CONTRIBUTING.md#the-homebrew-formula) and
   [The Scoop manifest](../../CONTRIBUTING.md#the-scoop-manifest).
   A tag with a hyphen (`vX.Y.Z-rc.1`) is a pre-release; see
   [CONTRIBUTING.md](../../CONTRIBUTING.md#changelog).

## Dependencies

| Tool | Needed for |
|---|---|
| The Trady binary | Everything; it is pure Go (`CGO_ENABLED=0`) and needs nothing else |
| `ffmpeg`, `ffprobe` (optional) | Reading media and cutting clips |
| `whisper-cli` and a model (optional) | Captions and moment scoring; see [captions.md](captions.md) |
| `yt-dlp` 2026.10.26 or newer (optional) | Adding a YouTube or TikTok link, only when links are on; see [links.md](links.md) |

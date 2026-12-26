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

## From source

```bash
git clone https://github.com/sgnd/trady.git
cd trady
make build
./bin/trady version
```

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

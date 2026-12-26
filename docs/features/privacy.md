# Privacy

Trady makes no network calls. Your recordings, transcripts and clips
stay on your machine.

## What runs

| Program | What it does | Network |
|---|---|---|
| `trady` | Keeps records in the sealed store under `~/.trady`; runs itself again as the worker of a long run | None: the binary has no network code |
| `ffprobe`, `ffmpeg` | Read and cut local media files | Trady gives them local paths only, read through the file protocol only (`-protocol_whitelist file`) |
| `whisper-cli` | Turns local audio into text with a local model file | None |
| `/usr/bin/security` (macOS) | Keeps the store key in the keychain | None |

`trady doctor` shows each tool it found, the whisper model, and the
`network` line.

A chat file you give `moment create --chat` is read on this machine, and
only the time of each message is kept, as counts per second: no name and
no text ([clips.md](clips.md#signals)).

## How this stays true

A test (`cmd/trady/privacy_test.go`) checks the binary for macOS, Linux
and Windows. It fails when a package that dials or speaks a network
protocol gets in, or when any package imports `net`. One importer is
allowed: on Windows, `golang.org/x/sys/windows` (used for file locks, the job object of a long run and the access list of the home folder)
imports `net` for socket types and opens no connection. A future feature that needs the network, such as the
paid cloud sync, must be opt-in and must change that test on purpose.

## What Trady does not do

- It does not download tools or models. `trady engine install` and
  `trady model install` print the command; you run it. `trady model
  install NAME --from FILE` checks a file you downloaded against its
  SHA-256 and copies it on this machine (see [captions.md](captions.md)).
- It does not send usage data.

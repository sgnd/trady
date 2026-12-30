# Privacy

Trady has no network code. Your recordings, transcripts and clips stay on
your machine. With links on, which only you can turn on, the yt-dlp you
installed fetches the links you give to `trady source add`
([links.md](links.md)).

## What runs

| Program | What it does | Network |
|---|---|---|
| `trady` | Keeps records in the sealed store under `~/.trady`; runs itself again as the worker of a long run | None: the binary has no network code |
| `ffprobe`, `ffmpeg` | Read and cut local media files | Trady gives them local paths only, read through the file protocol only (`-protocol_whitelist file`) |
| `whisper-cli` | Turns local audio into text with a local model file | None |
| `yt-dlp`, only with links on | Fetches the one video of a link you give | The link and your IP address go to the video site (and to a proxy you set); nothing goes to Efolusi |
| `/usr/bin/security` (macOS) | Keeps the store key in the keychain | None |

`trady doctor` shows each tool it found, the whisper model, the `links`
setting and the `network` line.

A chat file you give `moment create --chat` is read on this machine, and
only the time of each message is kept, as counts per second: no name and
no text ([clips.md](clips.md#signals)).

A subtitle file you import, and the files yt-dlp saved that `source read`
reads, are read on this machine too. The imported text is sealed in the
store with the other records. A file that `transcript export` or
`moment export` writes is a plain file where you asked for it, open to
you only (0600), and not encrypted.

## Links (off by default)

| When | What leaves | To whom |
|---|---|---|
| Links off (the default) | Nothing | Nobody |
| `source add LINK`, links on | The link Trady rebuilt, your IP address, and what yt-dlp sends to fetch the video | The video site and its servers, and a proxy you set, through yt-dlp |
| Never | Recordings, transcripts, moments, clips, the store and its key, your cookies and logins, usage data | Not to Efolusi, and not to the video site |

Links go on only with `trady config set links on`, typed by a person at a
terminal; no environment variable or flag turns them on. Trady passes no
cookies and no logins to yt-dlp, and gives it only the environment
variables [links.md](links.md#what-trady-passes-to-yt-dlp) lists. Trady
takes only links to youtube.com, youtu.be and tiktok.com; where the site
sends yt-dlp after that, such as to its own servers, is the site's and
yt-dlp's doing, and Trady does not see it.

## How this stays true

A test (`cmd/trady/privacy_test.go`) checks the binary for macOS, Linux
and Windows. It fails when a package that dials or speaks a network
protocol gets in, or when any package imports `net`. One importer is
allowed: on Windows, `golang.org/x/sys/windows` (used for file locks, the job object of a long run and the access list of the home folder)
imports `net` for socket types and opens no connection. Links do not change
that test: yt-dlp is a separate program you installed, and Trady only starts
it. A future feature that needs the network in Trady itself, such as the
paid cloud sync, must be opt-in and must change that test on purpose.

## What Trady does not do

- It does not download tools or models. `trady engine install` and
  `trady model install` print the command; you run it. `trady model
  install NAME --from FILE` checks a file you downloaded against its
  SHA-256 and copies it on this machine (see [captions.md](captions.md)).
- It does not send usage data.

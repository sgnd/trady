# Captions

Trady burns captions into clips. The speech is turned into text on your
machine by [whisper.cpp](https://github.com/ggml-org/whisper.cpp). No audio
or text leaves the machine.

## What you need

| Tool | Why | Check |
|---|---|---|
| `ffmpeg` | Reads the audio, cuts clips, burns captions | `trady engine test ffmpeg` |
| `whisper-cli` | Turns speech into timed text | `trady engine test whisper-cli` |
| A whisper model file | The speech model whisper-cli uses | `trady model test` |

Trady does not download anything. You install the tools and the model.

`trady engine list` and `trady model list` show what is found and what is
missing; `trady doctor` sums them up. `trady engine install NAME` and
`trady model install NAME` print where each comes from, its licence and
the exact command for your system; you run it. A command that lacks a tool
stops with `ENGINE_MISSING` or `MODEL_MISSING` (exit 3) and names the
command that shows how to get it.

## Install

macOS:

```bash
brew install ffmpeg whisper-cpp
```

Homebrew's `ffmpeg` is built without libass, so it cannot burn captions into
a clip. With it, `clip create` still cuts every clip and saves its captions
as an `.srt` file beside it. For burned-in captions Trady needs an ffmpeg
built with libass; the Homebrew formula `ffmpeg-full` is. It is keg-only,
so put its folder first on your `PATH`, then check:

```bash
brew install ffmpeg-full
export PATH="$(brew --prefix ffmpeg-full)/bin:$PATH"   # add this line to your shell profile to keep it
trady doctor
```

Trady uses the first `ffmpeg` on your `PATH`, and `trady doctor` says
whether it can burn captions.

Linux (Debian, Ubuntu): install `ffmpeg` with apt, then build whisper.cpp
and put `whisper-cli` on your `PATH`:

```bash
sudo apt install ffmpeg
git clone https://github.com/ggml-org/whisper.cpp
cd whisper.cpp
cmake -B build
cmake --build build -j --config Release
sudo cp build/bin/whisper-cli /usr/local/bin/
```

Windows: `winget install Gyan.FFmpeg`, then download `whisper-bin-x64.zip` from
the [whisper.cpp releases](https://github.com/ggml-org/whisper.cpp/releases)
and put `whisper-cli.exe` in a folder on your `PATH`.

## Get a model

Trady looks for the model in this order:

1. The file named by `TRADY_WHISPER_MODEL`.
2. `~/.trady/models/ggml-base.bin` (under `TRADY_HOME` when set).

Trady knows one model, `base` (`ggml-base.bin`, 147951465 bytes), with its
SHA-256. `trady model install base` prints how to get it. Download it, then
let Trady check it and copy it into that folder:

```bash
curl -fL -o ggml-base.bin https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.bin
trady model install base --from ggml-base.bin
```

`model install --from` refuses a file whose size or SHA-256 is not the
model's (`MODEL_CHECKSUM_MISMATCH`) and copies nothing. On Windows the
download is `curl.exe`; the same line runs in cmd and in PowerShell.
`trady model test` checks the model you have.

Larger models (`ggml-small.bin`, `ggml-medium.bin`) are more accurate and
slower. Trady knows the checksum of `base` only; point
`TRADY_WHISPER_MODEL` at another model to use it.

## How the captions look

Captions are word by word, in a style. The built-in style `highlight`
shows up to four words a line, and every word fills with colour while it
is spoken: white text that turns yellow, with a black outline, at the
bottom of the picture. The size follows the video, so vertical and
horizontal clips both read well. In a vertical clip (`clip create --frame
crop` or `blur`) the captions stand a quarter of the height above the
bottom, clear of the buttons a phone app lays over the lower part; a style
that stands higher keeps its own place. `trady style list` lists the styles and
`trady style show highlight` its values; `clip create --style NAME`
picks one. `transcript create` asks
whisper.cpp for word times and keeps them with the transcript.

whisper.cpp finds the language of the speech itself. `transcript create
--language CODE` names it instead, as one of the codes whisper.cpp knows
(`en`, `id`, `ms`, `ja` and 96 more; `auto` is the default). Name it when
whisper.cpp guesses wrong, as it can on a short recording or one that
mixes languages. Trady passes the code to whisper-cli as its own argument
after `-l` and refuses any other value with `USAGE` (exit 2). The
transcript keeps the language, the one given or else the one whisper.cpp
found, in its `language` field, and moments are scored with the cue words
of that language ([Clips](clips.md#scope)). An English-only model (a file
ending in `.en.bin`) transcribes English only.

`clip create --heading on` draws a heading over the captions in the
same style's font and text colour ([Heading](clips.md#heading)). With
`--teaser on` the clip opens with its teaser, and its captions run on the
clip's own clock: the teaser's words first, then the moment's
([Teaser](clips.md#teaser)).

A transcript made by v0.0.1 has line times only. Its clips get one
caption line per spoken segment; run `trady transcript create` again to get
word by word. Words in a recording cannot restyle the captions: style
blocks such as `{\an8}` are dropped.

## Use

```bash
trady transcript create ep1     # make and save the transcript
trady transcript create ep1 --language id   # the speech is Indonesian
trady transcript read ep1       # show it
trady clip create ep1           # clips get captions from the transcript
```

`clip create` makes the transcript itself when none is saved and the tools
are installed. Without them, clips are cut without captions; the `captions`
field in the result says why.

`clip create --captions MODE` says where the captions go:

| Mode | Captions |
|---|---|
| `burn` (default) | Into the picture. When this ffmpeg has no libass, in an `.srt` beside the clip, and the result says so |
| `file` | In an `.srt` beside the clip |
| `off` | None |

The `.srt` is written only once its clip was cut, and a later run that
burns the captions in removes the `.srt` an earlier run left beside the
clip.

The transcript is sealed in the store with the other records. `transcript remove`
removes it, and `source remove` removes it with the recording.

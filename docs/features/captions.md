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
brew install ffmpeg-full && export PATH="$(brew --prefix ffmpeg-full)/bin:$PATH"
brew install whisper-cpp
trady doctor
```

Captions are burned in with libass. Homebrew's `ffmpeg` is built without
it, so the line installs the formula `ffmpeg-full`, which has it. That
formula is keg-only, so the line puts its folder first on your `PATH`; add
the `export` line to your shell profile to keep it. With an ffmpeg without
libass, `clip create` still cuts every clip and saves its captions as an
`.srt` file beside it.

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

Trady knows three models by their size and SHA-256, as their publisher
gives them: `base` (`ggml-base.bin`, 147951465 bytes), the one it uses, and
the larger `small` (`ggml-small.bin`, 487601967 bytes) and `medium`
(`ggml-medium.bin`, 1533763059 bytes). `trady model install base` prints
how to get `base`. Download it, then let Trady check it and copy it into
that folder:

```bash
curl -fL -o ggml-base.bin https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.bin
trady model install base --from ggml-base.bin
```

`model install --from` refuses a file whose size or SHA-256 is not the
model's (`MODEL_CHECKSUM_MISMATCH`) and copies nothing. The command line
says what is wrong with the file; the MCP tool `model_install` gives one
answer for every path it cannot use ([mcp.md](mcp.md#errors)). On Windows the
download is `curl.exe`; the same line runs in cmd and in PowerShell.
`trady model test` checks `base` and each larger model you copied in.

### A larger model

`transcript create` (and `clip create`, when it makes the transcript) uses
the file `TRADY_WHISPER_MODEL` names when it is set, and otherwise
`ggml-base.bin` in `~/.trady/models` (`TRADY_HOME/models`). `small` and
`medium` are more accurate and slower. `trady model install small` prints
these commands; the variable then puts the model to use:

```bash
curl -fL -o ggml-small.bin https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-small.bin
trady model install small --from ggml-small.bin
export TRADY_WHISPER_MODEL="$HOME/.trady/models/ggml-small.bin"
trady model list
trady transcript create ep1
```

`trady model list` says which model a transcript uses. Any other whisper.cpp
model works by its path too: the list shows it as `custom`, and Trady does
not check its checksum. The path is absolute: a run works in another
folder, so a relative one stops with `MODEL_MISSING` (exit 3). Unset the
variable to go back to `base`.

### Voice detection

Over a long silence or music, whisper.cpp can write words nobody said.
`--voice-detection on` makes it look for voices first and transcribe only
those parts. The words keep their times in the recording; whisper.cpp
stretches the last word before a part it left out, so Trady ends such a
word where the silence after it starts. Over music, which is no silence,
it can stand until the next speech. It is off by default, so transcripts
made without it stay as before:

```bash
export TRADY_VAD_MODEL="$HOME/models/ggml-silero-v6.2.0.bin"
trady transcript create ep1 --voice-detection on
```

It is whisper-cli's own option (`--vad`), with whisper-cli's own limits. It
needs a small second model, a Silero VAD model in whisper.cpp's form
(MIT), which you get as you get the whisper model: the whisper.cpp project
publishes them at
[ggml-org/whisper-vad](https://huggingface.co/ggml-org/whisper-vad). Trady
looks only at the path in `TRADY_VAD_MODEL`, has no checksum for the file
and downloads nothing. CI tests with v6.2.0. Without the file, or with a
path that is not absolute, the command stops with
`MODEL_MISSING` (exit 3), and with a whisper-cli too old for the option
with `ENGINE_FAILED` (exit 1); no run starts. Soft speech can be taken for
silence, so read the transcript once. A transcript that `clip create`
makes itself is made without it: run `transcript create` first.

## How the captions look

Captions are word by word, in a style. The built-in style `highlight`
shows up to four words a line, and every word fills with colour while it
is spoken: white text that turns yellow, with a black outline, at the
bottom of the picture. The size follows the video, so vertical and
horizontal clips both read well. A phone recording stored sideways with a
rotation is laid out upright, as it is shown; `clip create` reads the size
again, so this holds for one an older Trady added too. A line too wide for the picture wraps
between the side margins. In a vertical clip (`clip create --frame crop`
or `blur`) the captions stand a quarter of the height above the
bottom, clear of the buttons a phone app lays over the lower part; a style
that stands higher keeps its own place. `transcript create` asks
whisper.cpp for word times and keeps them with the transcript.

`trady style list` lists the built-in styles, `trady style show NAME` the
values of one, and `clip create --style NAME` picks one:

| Style | How it looks |
|---|---|
| `highlight` (default) | White words that fill with yellow as each is spoken, black outline, four a line, at the bottom |
| `karaoke` | Big white capitals, two a line; each word turns green the moment it is spoken; in the middle |
| `boxed` | Dark words on a white box that fill with red as each is spoken, at the bottom |
| `lower-third` | Plain white words, up to five a line, no colour change, at the bottom left; the heading on a blue bar |
| `minimal` | Small plain white words with a thin outline, up to five a line, at the bottom |

A style also sets the look of the heading (`clip create --heading on`)
and how long it stands. Your own style is a file
([Style files](#style-files)).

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

## Style files

A style is a small JSON file: the template of a clip's caption and
heading layers. The built-in styles are such files too, inside Trady,
and are read the same way as yours. To make your own, write a built-in
style to a file, change it, and cut with it:

```bash
trady style export highlight --to ./brand.json   # never writes over a file
trady style show ./brand.json                    # checks it
trady clip create ep1 --style ./brand.json
```

`--style` and `style show` read a value that ends in `.json`, or holds a
`/` or `\`, as a file; any other value is the name of a built-in style.
Over MCP the path of a style file is absolute. This is `highlight` as
`style export` writes it:

```json
{
  "format": 1,
  "name": "highlight",
  "about": "white words that fill with yellow as each is spoken, black outline, at the bottom",
  "font": "Arial",
  "size_percent": 6,
  "bold": true,
  "capitals": false,
  "text": "#FFFFFF",
  "spoken": "#FFD400",
  "highlight": "fill",
  "outline": "#000000",
  "outline_width": "normal",
  "box": "",
  "position": "bottom",
  "margin_percent": 8,
  "words_per_line": 4,
  "heading": {
    "font": "Arial",
    "size_percent": 6,
    "bold": true,
    "text": "#FFFFFF",
    "box": "#000000",
    "for_sec": 3,
    "fade_ms": 200
  }
}
```

| Key | Values |
|---|---|
| `format` | `1`, the form of the file |
| `name` | Lower-case letters, digits and `-`, at most 32, starting with a letter; the result and the clip's `.json` name the style by it |
| `about` | One line of at most 120 characters |
| `font`, `heading.font` | The name of an installed font, in letters, digits, spaces and `. _ -`, such as `Arial`. libass finds it among the fonts of the system and uses another when it is missing; a font is never a file path |
| `size_percent`, `heading.size_percent` | The text height as a share of the video's shorter side: 2 to 15 |
| `bold`, `capitals`, `heading.bold` | `true` or `false`; `capitals` writes the caption words in capital letters |
| `text`, `spoken`, `outline`, `heading.text` | Colours as `#RRGGBB`: a word before it is spoken, while it is spoken, and around the letters |
| `highlight` | `fill` (the word fills from left to right while it is spoken), `jump` (it turns `spoken` at once) or `none` (it stays `text`) |
| `outline_width` | `none`, `thin`, `normal` or `thick` |
| `box`, `heading.box` | The colour of a box behind the text as `#RRGGBB`; for the captions `""` is no box. A box is drawn in place of the outline |
| `position` | `bottom`, `bottom-left`, `middle` or `top` |
| `margin_percent` | How far the captions stand from their edge, as a share of the height: 0 to 45 (not used in the middle). In a vertical clip, captions at the bottom stand at least 25% above it |
| `words_per_line` | 1 to 8; a line also ends at a sentence end, a pause, or the end of a span. A line wider than the frame wraps; the built-in styles fit lines of six-letter words in a vertical clip |
| `heading.for_sec` | How long the heading stands when `--heading-for` does not say: 1 to 60 seconds, or `0` for the whole clip |
| `heading.fade_ms` | How long the heading fades in and out: 0 to 1000 milliseconds |

Trady reads a style file strictly, so a file someone shares can change
how text looks and nothing else. It holds data, never code. A file over
64 KiB, a file that is not one JSON object, a key Trady does not know
(keys are matched in the capitals shown), a key that is missing or there
twice, or a value out of its range stops `clip create` and
`style show` with `STYLE_INVALID` (exit 2) before a run starts; the
message names the key. A path that is not there is `FILE_NOT_FOUND`
(exit 3). Only a regular file is read, checked on the open file, so a
pipe cannot make Trady wait. No value can add a field, a line
or a style tag to the captions file. A run cuts with the style as
`clip create` read it when the run started, also when the file changes
later. The result of `clip create` and its `--dry-run` name the style
(`style`) and the file (`style_file`); the `.json` beside each clip
names the file without its folder ([Output](output.md#clip-sidecar)).

## Use a subtitle file

When you have subtitles of the recording, use them instead of
transcribing. This needs no whisper-cli and no model:

```bash
trady transcript import ep1 --from ./ep1.srt
trady transcript import ep1 --from ./ep1.id.vtt --language id
trady moment create ep1       # score the moments from it
```

The file takes the place of the transcript the recording has; `--dry-run`
says so and changes nothing. `--language` names the file's language for
the cue words moments are scored with; without it, moments are scored in
English.

| | With `transcript create` | With `transcript import` |
|---|---|---|
| Word times | Each word has its own | None |
| Captions in a clip | Word by word, in the style | One plain line per segment; the style's word colours do not apply |
| Teaser | Yes | None: a clip is cut without it, with a note |
| `--cut-pauses on` | Yes | The pauses stay, with a note |
| Scored moments | Edges by word | Edges by cue |

A `.vtt` with a time inside its lines for each word is read by the line
too. The result says that word times are missing, and so does the
`captions` field of `clip create`.

What Trady makes of the file:

- What the file holds decides its form, not its name: a file that starts
  with `WEBVTT` is a `.vtt`, else it is an `.srt`. The text is UTF-8, or
  UTF-16 with a byte order mark.
- Tags (`<i>`, `<font>`, `<v Name>`, `{\an8}`), control characters and
  characters that turn the direction of the text are dropped.
- Cues out of order are put in order. A cue that runs into the next one
  ends where the next one starts; two cues at the same time become one.
- A line that a rolling caption shows again from the cue before it is
  kept once.
- A cue that is only a sound (`[Music]`), has no text, has broken times,
  is over 1,000 characters, or starts after the end of the recording is
  skipped, and the result counts it.

A file over 16 MiB, one with more than 100,000 cues, or with more
than 400 cues or 6,000 characters in a minute, one in another encoding, and one with no cue Trady can use stop with
`SUBTITLE_INVALID` (exit 2), and the transcript stays as it was. A path
that is not a file is `FILE_NOT_FOUND` (exit 3). The file itself is only
read.

## Subtitles of the whole recording

```bash
trady transcript export ep1 --to ./ep1.srt
```

It writes the transcript as one `.srt` on the recording's own clock, one
cue per segment, for a video player, a video site or a translator. A
translated file comes back in with `transcript import`. The file ends in
`.srt`, its folder is there already, and it is the owner's only (mode
0600), as the `.srt` beside a clip is.

A file that is there stops it with `FILE_EXISTS` (exit 8). With
`--overwrite` it replaces a file that Trady wrote there and that is still
as Trady wrote it: a file you edited since is yours, and stays. After
`source remove` Trady no longer knows the file as its own.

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

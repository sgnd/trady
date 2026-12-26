# Clips

## Flow

```bash
trady source add ep1 ./long.mp4
trady clip create ep1 --to ./exports
trady clip list ep1
trady status
```

`clip create` runs the steps that are missing: it makes the transcript
when whisper.cpp and a model are installed and none is saved, and the
moments when the recording has none. Each step has its own command too:

```bash
trady transcript create ep1   # the timed text
trady moment create ep1       # score it and save the best moments
trady moment list ep1         # see them, with their IDs
trady moment remove ep1 3f2a9c1d   # drop one before cutting
trady clip create ep1         # cut the moments that are left
```

`trady source add NAME PATH` names one recording; `trady source add
PATH...` adds each file under the name of its file. With two words, the
first is a path when it is a file, or when it has a `/` or a recording's
file ending (`.mp4`, `.mov`, `.wav` and the like): such a word that is not
there stops with `FILE_NOT_FOUND`, and nothing is added.

## Records (sealed)

| Record | What it holds |
|---|---|
| `source` | Path of a local media file, plus duration and size when ffprobe is installed |
| `transcript` | Timed text of a source, made locally (see [captions.md](captions.md)) |
| `moment` | One window of a source, scored or picked |
| `clip` | The file of one moment, named before its cut starts, the `.srt` and `.json` Trady wrote beside it, and whether it was rendered or why its cut failed |
| `run` | One `clip create` or `transcript create`: what its worker does and how it ended; `trady status` lists them by start, oldest first, and `--limit N` shows the N newest |

Moments, clips and runs hang on their source. `source remove` removes the
source and every record on it; files on disk are never removed.

## Scope

With a transcript, `moment create` scores moments locally: it builds 15 to
60 second windows on sentence edges and ranks them by cue words, questions,
numbers and how lively the speech is. It needs no model and is a simple
ranking, not an AI judge. The edges of a scored moment sit in the
pauses of the recording: ffmpeg's `silencedetect` reads up to 1.5 s of
audio around each edge, and the moment starts up to a quarter of a second
before the speech of its first word and ends up to a quarter of a second
after the speech of its last word, so a clip neither opens inside its
first word nor ends on the next one. Where the audio shows no pause, the
moment starts a quarter of a second before its first word (never before
the start of the word before it) and ends a quarter of a second before
the next word, never before its own last word starts. Speech that runs on with only commas is split at a comma once a
part passes 15 seconds, and at its longest pause before 30 seconds, so a
window can start inside it. Without a transcript, or when no 15 to 60
second span of it ends on a sentence end, it falls back to evenly spaced
windows. The `selection` field in the result says which and why.
`moment create` replaces the scored moments and the clips of the last
scoring; picked moments stay.

You can pick the moments yourself with `trady moment add NAME --start SEC
--end SEC [--title TEXT]`: each pick is 5 to 180 seconds long, picks may
not overlap, and a recording has at most 8. When there are picks,
`clip create` cuts exactly those. `trady moment remove NAME --picked`
removes them, and `--all` removes every moment. An AI agent that removes
more than 3 moments at once stops with `CONFIRM_REQUIRED` (exit 6); it adds
`--yes` after the person agreed. A pick is cut at exactly the times you
give: no lead-in is added.

`clip create` cuts the moments the recording has, and scores new ones
only when it has none, or when it made the transcript in the same run.
After `trady transcript create`, run `trady moment create NAME` to score
the new transcript. Each run replaces the clip records of the last one,
each as it starts to write over that clip's file; a run that was stopped
keeps the records of the files it did not reach.
Clips are cut with ffmpeg. `clip create` exits 0 only when every clip
exists. Without ffmpeg it starts nothing and fails with `ENGINE_MISSING`
(exit 3); `trady engine install ffmpeg` shows how to install it. If ffmpeg
is there but a cut fails, it fails with `RENDER_FAILED` (exit 1). With
whisper.cpp and a model, captions are burned in; `--style` and
`--captions` change how ([captions.md](captions.md)). `--frame` cuts
vertical 9:16 clips ([Vertical clips](#vertical-clips)). Beside each clip
goes a `.json` that says what it is: the recording, the times, the
moment, the frame, the captions and the words spoken
([output.md](output.md#clip-sidecar)); `--sidecar off` writes none.

A clip never goes over a file that is there. With `--overwrite`, `clip
create` replaces a clip that a clip record says Trady made, and the `.srt`
and `.json` beside it when the record says Trady wrote them, also one that a
stopped run or a failed cut left; any other
file stops the run with `FILE_EXISTS` (exit 8) before a clip is cut. `clip create --dry-run` lists the files it would
write.

ffmpeg cuts each clip into a new folder of Trady's own beside it
(`.trady-cut-*`), and Trady then moves the clip, its `.srt` and its `.json`
into place. With `--sidecar off` and `--overwrite`, a `.json` Trady wrote
beside a clip it cuts again goes, since it says what the old cut was.
Trady never writes through a link: a link at the clip's or the `.srt`'s
name makes the clip fail with a note that says so, and the link stays as it
was. A regular file that comes to either name during the run stays as it
is and the clip fails, except with `--overwrite` where the run replaces a
clip Trady made: there that file is replaced. The `.json` follows the same
rules, but its clip stays cut: a link at its name, or a regular file that
comes to it during the run, stays as it is, and the clip gets a note that
its `.json` was not written. With `--overwrite`, where the run replaces a
`.json` Trady made, a regular file there is replaced.

The `.trady-cut-*` folder is removed after the cut, also after a failed
cut or a `--stop`. A hard stop (the process killed, a power cut) can leave
one, with a partial clip in it. Trady does not remove such a folder later,
since another run into the same folder may be using it: remove it by hand
when no `clip create` runs there.

## Vertical clips

`clip create --frame MODE` says which picture each clip gets:

| Mode | Clip |
|---|---|
| `original` (default) | The recording's own size and shape |
| `crop` | Vertical 9:16, 1080x1920: the picture fills the frame, and what sticks out on the sides is cut off evenly |
| `blur` | Vertical 9:16, 1080x1920: the whole picture in the middle, over a blurred copy of itself that fills the frame |

```bash
trady clip create ep1 --frame crop
trady clip create ep1 --frame blur --dry-run   # shows the ffmpeg filter
```

Both vertical modes are one ffmpeg filter and need no model: `crop` keeps
the middle of the picture, so a speaker at the edge can fall outside it;
`blur` keeps everything. Both first make the pixels square
(`scale=iw*sar:ih`), so a recording stored with wide pixels, such as
1440x1080 shown as 16:9, keeps its shape. These are the filters
`--dry-run` shows:

| Mode | ffmpeg `-vf` |
|---|---|
| `crop` | `scale=iw*sar:ih,setsar=1,scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920,setsar=1` |
| `blur` | `scale=iw*sar:ih,setsar=1,split[back][front];[back]scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920,boxblur=20:2[blurred];[front]scale=1080:1920:force_original_aspect_ratio=decrease[sharp];[blurred][sharp]overlay=(W-w)/2:(H-h)/2,setsar=1` |

Captions are drawn on the vertical picture, after the frame is made. In a
vertical clip they stand a quarter of the height above the bottom, clear
of the buttons a phone app lays over the lower part
([captions.md](captions.md#how-the-captions-look)).

A recording that ffprobe read and found no picture in (audio only) has no
vertical frame: `--frame crop` or `blur` stops with `FRAME_UNSUPPORTED`
(exit 2) before a run starts. The result of a run, and of `--dry-run`,
names the frame and the size of the clips (`frame`, `width`, `height`).

## Long runs

Transcribing and cutting take minutes, longer than an AI agent's tool call
waits. So `transcript create` and `clip create` start a run: a worker
process, Trady itself, that keeps going when the command ends.

```bash
trady clip create ep1 --wait 0          # start it and return at once
trady status                            # every run, going or ended
trady clip create ep1 --attach ID       # read its log on and wait for its end
trady clip create ep1 --attach ID --stop     # stop it, and ffmpeg with it
trady clip create ep1 --attach ID --remove   # remove an ended run's log and record
```

- The command follows the run's log for `--wait` (1 minute when not
  given). A run that ends in time gives its result and its exit code. A
  run still going ends the command with exit 7, `RUN_WAIT_TIMEOUT`: the
  result holds the run ID first, the log up to now and `next_from`, and the
  hint names `--attach ID --offset N`, which reads on from there.
- A run ID is 52 letters (256 random bits). The run's log is in
  `~/.trady/runs/<ID>/` (folder 0700, file 0600). A log read to its end
  goes; a run that ended more than 7 days ago goes when the next run
  starts; a running run never goes. `status` keeps the record of an ended
  run until then.
- One transcription or cut works at a time. The next run waits, and
  `status` shows it `queued`.
- `--stop` takes the worker's process ID from the run's record in the
  store, never from the log folder, and only while the worker holds its
  run, so another process never gets the signal. On macOS and Linux it
  asks the worker and its ffmpeg or whisper-cli to end, then ends them
  after 10 seconds.
- A run whose worker ended without saying how shows as `lost`; `--attach`
  then answers `RUN_PROCESS_MISSING`.
- While a run of a recording goes, `source remove`, `transcript remove`,
  `moment remove`, `moment create` and `moment add` stop with
  `SOURCE_BUSY` (exit 8): the run's worker reads and writes those records.

On Windows the worker starts detached from the console, and a job object
ends ffmpeg and whisper-cli with a stopped worker. CI tests the worker
there (start, `--attach`, `--stop`, `--remove`, one run at a time) with a
stand-in job; the cut with ffmpeg and the transcript with whisper-cli are
tested on Linux only. `trady schema` says so on both commands.

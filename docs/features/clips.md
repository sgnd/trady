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
| `clip` | The rendered file of one moment, or why it was skipped |
| run | One `clip create`: what it cut and how it ended; `trady status` lists them by start, oldest first, and `--limit N` shows the N newest |

Moments, clips and runs hang on their source. `source remove` removes the
source and every record on it; files on disk are never removed.

## Scope

With a transcript, `moment create` scores moments locally: it builds 15 to
60 second windows on sentence edges and ranks them by cue words, questions,
numbers and how lively the speech is. It needs no model and is a simple
ranking, not an AI judge. Without a transcript it falls back to evenly
spaced windows. The `selection` field in the result says which.
`moment create` replaces the scored moments and the clips of the last
scoring; picked moments stay.

You can pick the moments yourself with `trady moment add NAME --start SEC
--end SEC [--title TEXT]`: each pick is 5 to 180 seconds long, picks may
not overlap, and a recording has at most 8. When there are picks,
`clip create` cuts exactly those. `trady moment remove NAME --picked`
removes them, and `--all` removes every moment. An AI agent that removes
more than 3 moments at once stops with `CONFIRM_REQUIRED` (exit 6); it adds
`--yes` after the person agreed.

`clip create` cuts the moments the recording has, and scores new ones
only when it has none, or when it made the transcript in the same run.
After `trady transcript create`, run `trady moment create NAME` to score
the new transcript. Each run replaces the clips of the last one. Clips are
cut with ffmpeg. `clip create` exits 0 only when every clip exists.
Without ffmpeg it keeps the moments, marks each clip `skipped` and fails
with `ENGINE_MISSING` (exit 3); install ffmpeg and run it again. If ffmpeg
is there but a cut fails, it fails with `RENDER_FAILED` (exit 1). With
whisper.cpp and a model, captions are burned in.

# Media projects

## Flow

```bash
trady source add ./long.mp4 --name ep1
trady project create ep1 --name ep1-cuts
trady project run ep1-cuts --out ./exports
trady moment list ep1-cuts
trady clip list ep1-cuts
trady job list
```

## Records (sealed)

| Record | What it holds |
|---|---|
| `source` | Path of a local media file, plus duration and size when ffprobe is installed |
| `project` | The source it cuts, and its status |
| `moment` | One window of the source, scored or picked |
| `clip` | The rendered file, or why it was skipped |
| `transcript` | Timed text of a source, made locally (see [captions.md](captions.md)) |
| `job` | Progress of one `project run` |

## Scope

With a transcript, `project run` scores moments locally: it builds 15 to 60
second windows on sentence edges and ranks them by cue words, questions,
numbers and how lively the speech is. It needs no model and is a simple
ranking, not an AI judge. Without a transcript it falls back to evenly
spaced placeholders. The `selection` field in the result says which.

You can pick the moments yourself with `trady moment set PROJECT --start SEC
--end SEC [--title TITLE]`: each pick is 5 to 180 seconds long, picks may not
overlap, and a project has at most 8. When there are picks, `project run`
cuts exactly those. `moment set PROJECT --clear` removes them.

Each run replaces the scored moments and the clips of the last run; picked
moments stay. Clips are cut with ffmpeg. `project run` exits 0 only when every clip exists. Without ffmpeg it
keeps the moments, marks each clip `skipped` and fails with `TOOL_MISSING`
(exit 6); install ffmpeg and run it again. If ffmpeg is there but a cut fails,
it fails with `RENDER_FAILED` (exit 1). With whisper.cpp and a model, captions are burned in. Full transcript + LLM scoring is not claimed as production-ready.

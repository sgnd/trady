# Output

Every command prints either:

- text in a terminal (tables and lines for people), or
- JSON when its output is not a terminal (a pipe, a file, a script), or with
  `-o json` / `TRADY_OUTPUT=json`: one envelope for everything, errors too,
  on stdout ([Errors](#errors)).

```json
{
  "ok": true,
  "command": "source list",
  "data": { },
  "meta": { "contract": 1, "version": "dev", "duration_ms": 12 }
}
```

`-o json|text|auto` sets the format; any other value is a usage error.
`auto`, the same as no `-o`, chooses between the two as above. `-o text`
gives text in a pipe as well.

Agents must set `TRADY_AGENT=1` if stdin looks like a TTY so Trady never prompts.
Trady also treats the caller as an AI agent, and never prompts it, when
stdin or stderr is not a terminal, when an ssh login comes from this
computer, or when a variable that AI agent tools set in their shell is set,
whatever its value: `CLAUDECODE`, `CLAUDE_CODE_ENTRYPOINT`, `GEMINI_CLI`,
`CODEX_SANDBOX`, `CODEX_THREAD_ID`, `CURSOR_AGENT`, `KOMANDO_AGENT`,
`AI_AGENT`, `KOMANDO_SSH_GATE` (set for a session through komando's ssh
gate). This list, the same as komando's, cannot be complete.

Three things are for a person: `config set links on`, removing more than
3 items at once without `--yes`, and `agent skill install` for the home
folder. That install is refused with `NEEDS_PERSON`, without a question,
whenever Trady treats the caller as an agent: run it in a terminal, or add
`--project` or `--dry-run`. For the other two, an agent signal (`TRADY_AGENT=1`, one of
the variables, an ssh login from this computer) is refused with
`NEEDS_PERSON` or `CONFIRM_REQUIRED`. A person who runs Trady from a script
or with stdin or stderr piped, with no agent signal, is asked at the
terminal device (`/dev/tty`; `CONIN$` and `CONOUT$` on Windows): type the
words it asks for to go on. With no terminal device, or no answer at it,
the command stops with `NEEDS_PERSON` and says which: run it in a terminal,
or add `--dry-run` to see its steps without changing anything. For a
removal in a script, a person adds `--yes`, and the command removes the
items without the question.
A list cut at `--limit` sets `meta.truncated: true`, and in text prints a
note on stderr that says which items it shows: the first N, or for `status`
the newest N. A command run with `--dry-run` sets `meta.dry_run: true`:
its data says what it would change, and it changed nothing. Every command
that changes something takes `--dry-run`.

A command that starts or follows a long run prints the run in `data`:
`run` (its ID) first, then `kind`, `source`, `status`, `exit_code`, `log`,
`next_from` while it may still write, and `result`, the command's own
result. In text, the log shows as it comes.

`clip create` gives in its result, and in its `--dry-run` data, `style`
(the caption style's name) with `style_file` (the absolute path of the
style file of `--style`; none for a built-in style), `frame`
(`original`, `crop` or `blur`) with `width` and `height`, the size of each
clip when it is known, `heading`, `teaser`, `cut_pauses` and `loudness` (`on` or `off`), with
`heading_note` when some clips got no heading because their moment has
no title of its own or this ffmpeg has no libass, `teaser_note` when some clips got no teaser because
their moment has no 2 to 3 seconds of speech with word times, and
`sidecar` (`on` or `off`). With `--cut-pauses on` it also gives
`pauses_cut` (how many pauses were cut short, over all clips),
`pauses_sec` (how many seconds that took out of the moments) and
`pauses_note` when some clips keep their pauses, and why, or when a
moment has more than 150, and how many stay; the `--dry-run`
gives the same numbers when the moments and the transcript are there, and
leaves them out when the run makes either first. Its result also has `out_dir`, the folder, and
`files`, the full absolute path of every file the run wrote: each clip, and
the `.srt` and `.json` beside it. It is an empty list when the run wrote
none. As text, each file is a line `wrote PATH`. A run read back with
`--attach` gives the same list. In the `--dry-run` data `files` lists what
the run would write, when the moments are known. `--dry-run` also adds
`filter`, the ffmpeg video filter of a vertical frame, `heading_text` and `heading_for` with a
heading, and `graph`, the ffmpeg `-filter_complex` that joins a teaser to
its clip (with `--loudness on`, the loudness of the joined sound too).

`moment create` gives `clip_records_dropped` when the clip records of
scored moments it did not make again went (their files stay), and
`signals` (the signals that scored the moments) and
`signal_notes` (why a signal it was asked for is not used, and what of a
chat file was skipped) when `--signals` or `--chat` named more than the
words, and each scored moment then has `signals`: `signal` (`words`,
`loudness`, `chat`, `scene` or `topic`), `part` (0 to 1; none for `words`) and
`points`, what it added to the score ([clips.md](clips.md#signals)).
Without them the result is as before.

`source read` gives `folder`, `has_transcript` (an import would replace it), `info` (when there is an info file: `file`,
`title`, `uploader`, `upload_date`, `language`, `chapters` and
`most_replayed`, each with `start_sec` and `end_sec`), `subtitles` (each
with `file`, `language` as its name says it, `format`, `cue_count` and
`next`), `chat` (`file`, `messages` and `next`) and `notes`, the files it
could not use and why. `next` is the command that uses the file; on Windows `NAME` or `FILE` in
it stands for a name that cannot be quoted safely there.

`transcript import` gives `file` (the absolute path), `format` (`srt` or
`vtt`), `segment_count`, `word_count` (always 0: a subtitle file gives no
word its own time), `skipped_count`, `replaced` (the recording had a
transcript) and `note`, what the transcript lacks and what of the file was
changed. `transcript read` gives such a transcript with `imported` (`srt`
or `vtt`), an empty `model`, and segments without `words`.

`transcript export` gives `file` (the absolute path), `format` (`srt`)
and `cue_count`. `moment export` gives `file`, `format` (`edl` or `csv`),
`count`, `selection` (`picked` or `scored`) and, for an `.edl`,
`frame_rate`.

The MCP server (`trady agent mcp start`) gives each tool's result as this
envelope too ([mcp.md](mcp.md)).

## Clip sidecar

`clip create` writes a JSON file beside each clip it cuts, with the clip's
name and `.json`: `3f2a9c1d.mp4` gets `3f2a9c1d.json`. It says what the
clip is, for a program that posts or files it, or an agent that picks one.
`--sidecar off` writes none. The clip's record in `clip list` names it
(`sidecar`).

```json
{
  "contract": 1,
  "version": "v1.1.0",
  "clip": "3f2a9c1d.mp4",
  "source": "ep1",
  "moment": "3f2a9c1d0b6e4a7c8d1e2f3a4b5c6d7e",
  "title": "Why the plan failed",
  "category": "picked",
  "score": 100,
  "picked": true,
  "start_sec": 30,
  "end_sec": 62.5,
  "frame": "crop",
  "width": 1080,
  "height": 1920,
  "captions": { "mode": "burn", "style": "highlight", "burned": true },
  "text": "The plan failed because nobody asked the users first."
}
```

| Field | Meaning |
|---|---|
| `contract` | The form of this file, 1. New fields may come; a field that changes its meaning raises it |
| `version` | The Trady that wrote it |
| `clip` | The clip's file name, in the same folder |
| `source` | The recording's name in Trady's list |
| `moment`, `title`, `category`, `score`, `picked` | The moment the clip was cut from, as `moment list` shows it; `picked` is true for a moment picked with `moment add` |
| `start_sec`, `end_sec` | Where the clip starts and ends in the recording, in seconds |
| `frame`, `width`, `height` | The clip's frame and size; no size when the recording's size is not known |
| `captions` | `mode` (`burn`, `file` or `off`, as asked), `style`, `burned` (the captions are in the picture), `srt`, the file name of the `.srt` beside the clip when Trady wrote one, and `style_file`, the file name of the style file without its folder when the style came from one |
| `heading` | Only when the clip was cut with a heading: `text` as given, `start_sec` and `end_sec` (when it comes and goes, in seconds from the clip's start; it comes where the moment starts, after a teaser) and `burned` (it is in the picture) |
| `teaser` | Only when the clip opens with a teaser: its `start_sec` and `end_sec` in the recording; the moment starts `end_sec - start_sec` seconds into the clip, less the `pauses` between those two times |
| `pauses` | Only when `--cut-pauses on` cut any: the `start_sec` and `end_sec` of each stretch of the recording that is not in the clip. The clip is that much shorter than `end_sec - start_sec` |
| `loudness` | Only when the clip was cut with `--loudness on`: the ffmpeg filter that brought its sound to one level (`loudnorm=I=-14:TP=-1.5:LRA=11,aresample=48000`) |
| `text` | The words spoken in the moment, from the transcript; empty without a transcript |
| `signals` | Only when the moment was scored with `moment create --signals`: what each signal added to its score, as the moment has it ([clips.md](clips.md#signals)) |

The file is the owner's only (mode 0600), as the `.srt` is. It goes into
place the way the clip does, never over a file Trady did not make
([clips.md](clips.md#scope)). A clip whose sidecar could not be written
stays cut, with a note in `clip list` that says why.

## Errors

In JSON an error goes to stdout, as every result does, not to stderr: read
`ok` or the exit code. An error envelope has `ok: false` and `error` with
`code`, `message` and
`hint`; the hint is the next step. `trady schema` prints every code with
its exit code, meaning and usual hint (`errors`). A code is
`<SUBJECT>_<OUTCOME>`, as in Komando, and is never renamed once released.
An error envelope may carry `data` too: a run still going says how to
come back to it, and a run that failed gives its log.

As text (in a terminal, or with `-o text`), an error goes to stderr in the
shape Komando gives it: what
happened, the next step, then the code to look up. A stop for safety
(exit 6) starts with `Stopped:` and says that nothing was changed.

```text
Error: no recording named "ep1"
Hint: see the names with `trady source list`
(code SOURCE_NOT_FOUND, exit 3)
```

## Exit codes

The exit codes are Komando's, so an agent that knows one knows the other.
Trady has no server, so Komando's 4 and 5 are not used.

| Exit | Meaning | Some of its codes |
|---|---|---|
| 0 | done | |
| 1 | failed on this computer | `RENDER_FAILED`, `RUN_STOPPED`, `MODEL_CHECKSUM_MISMATCH`, `LINK_FETCH_FAILED`, `STORE_LOCKED`, `STORE_DAMAGED`, `ERROR` |
| 2 | a command, flag or argument is wrong | `USAGE`, `FILE_UNSUPPORTED`, `FRAME_UNSUPPORTED`, `HEADING_UNSUPPORTED`, `CHAT_INVALID`, `SUBTITLE_INVALID`, `STYLE_INVALID`, `LINK_INVALID`, `STORE_PASSPHRASE_INVALID` |
| 3 | a recording, file, item or program it needs is not there | `SOURCE_NOT_FOUND`, `FILE_NOT_FOUND`, `ENGINE_MISSING`, `MODEL_MISSING`, `RUN_NOT_FOUND` |
| 6 | stopped for safety: it needs a person, or a person's yes | `NEEDS_PERSON`, `CONFIRM_REQUIRED`, `LINKS_ON_REQUIRED` |
| 7 | a wait ran out | `RUN_WAIT_TIMEOUT` |
| 8 | the state is not what the command expected | `SOURCE_EXISTS`, `FILE_EXISTS`, `RUN_BUSY`, `SOURCE_BUSY`, `STORE_BUSY`, `STORE_KEY_EXISTS` |

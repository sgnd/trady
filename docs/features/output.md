# Output

Every command prints either:

- text in a terminal (tables and lines for people), or
- one JSON envelope when stdout is not a TTY, or with `-o json` / `TRADY_OUTPUT=json`.

```json
{
  "ok": true,
  "command": "source list",
  "data": { },
  "meta": { "contract": 1, "version": "dev", "duration_ms": 12 }
}
```

`-o` takes `json`, `text` or `auto`; any other value is a usage error.
Agents must set `TRADY_AGENT=1` if stdin looks like a TTY so Trady never prompts.
A list cut at `--limit` sets `meta.truncated: true`, and in text prints a
note on stderr. A command run with `--dry-run` sets `meta.dry_run: true`:
its data says what it would change, and it changed nothing. Every command
that changes something takes `--dry-run`.

A command that starts or follows a long run prints the run in `data`:
`run` (its ID) first, then `kind`, `source`, `status`, `exit_code`, `log`,
`next_from` while it may still write, and `result`, the command's own
result. In text, the log shows as it comes.

`clip create` gives in its result, and in its `--dry-run` data, `frame`
(`original`, `crop` or `blur`) with `width` and `height`, the size of each
clip when it is known; `--dry-run` adds `filter`, the ffmpeg video filter
of a vertical frame.

## Errors

An error envelope has `ok: false` and `error` with `code`, `message` and
`hint`; the hint is the next step. `trady schema` prints every code with
its exit code, meaning and usual hint (`errors`). A code is
`<SUBJECT>_<OUTCOME>`, as in Komando, and is never renamed once released.
An error envelope may carry `data` too: a run still going says how to
come back to it, and a run that failed gives its log.

## Exit codes

The exit codes are Komando's, so an agent that knows one knows the other.
Trady has no server, so Komando's 4 and 5 are not used.

| Exit | Meaning | Some of its codes |
|---|---|---|
| 0 | done | |
| 1 | failed on this computer | `RENDER_FAILED`, `RUN_STOPPED`, `MODEL_CHECKSUM_MISMATCH`, `STORE_LOCKED`, `STORE_DAMAGED`, `ERROR` |
| 2 | a command, flag or argument is wrong | `USAGE`, `FRAME_UNSUPPORTED`, `STORE_PASSPHRASE_INVALID` |
| 3 | a recording, file, item or program it needs is not there | `SOURCE_NOT_FOUND`, `FILE_NOT_FOUND`, `ENGINE_MISSING`, `MODEL_MISSING`, `RUN_NOT_FOUND` |
| 6 | stopped for safety: it needs a person, or a person's yes | `NEEDS_PERSON`, `CONFIRM_REQUIRED` |
| 7 | a wait ran out | `RUN_WAIT_TIMEOUT` |
| 8 | the state is not what the command expected | `SOURCE_EXISTS`, `FILE_EXISTS`, `RUN_BUSY`, `SOURCE_BUSY`, `STORE_BUSY`, `STORE_KEY_EXISTS` |

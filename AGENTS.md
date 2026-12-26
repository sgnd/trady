# Instructions for AI agents: using Trady

Copy this file, or have the human run `trady agent skill install`: it adds
the Trady skill for Claude Code, Codex, Cursor and Gemini CLI. Set
`TRADY_AGENT=1` under a pseudo-terminal.

Trady is local-first (sealed `~/.trady`). Not a SaaS API client.

## Rules

1. Start with `trady doctor` and `trady list`; `trady schema` lists every command, exit code and error code.
2. Give every argument on the CLI; never expect a prompt.
3. Do not read/write `~/.trady` or change `TRADY_HOME`.
4. Flow: `source add NAME PATH` → `clip create NAME` → `clip list NAME`.
   To pick the moments yourself: `moment add NAME --start SEC --end SEC
   --title TEXT`, then `clip create NAME`; `moment remove NAME --picked` undoes it.
5. On `NEEDS_PERSON` or other exit 6 stops, stop and ask the human. Removing more than 3
   moments at once stops with `CONFIRM_REQUIRED`: add `--yes` only after the human agrees.
6. Prefer `-o json` when branching. Read `error.code` and `error.hint`.
7. A missing ffmpeg, whisper-cli or model (`ENGINE_MISSING`, `MODEL_MISSING`, exit 3) is the human's to install: show them
   the command `trady doctor` prints. `engine install` and `model install` are theirs to run (`NEEDS_PERSON`; `--dry-run` is yours).
   The home-wide `trady agent skill install` is theirs to run (`--project` and `--dry-run` are yours).
8. `transcript create` and `clip create` start a long run and wait `--wait` (1m). Exit 7 (`RUN_WAIT_TIMEOUT`) means it still runs:
   come back with the hint's `--attach ID --offset N`; never start it again. `trady status` lists the runs.
9. Every command that changes something takes `--dry-run`: use it to see what would change before you change it.
10. Over MCP (`trady agent mcp start`), each tool is the command of the same name (`source_add` is `source add`), its arguments are the command's flags and words, paths are absolute, and its result is the command's JSON. The same rules hold.
11. When whisper.cpp finds the wrong language (`language` in `transcript read`), run `transcript create NAME --language CODE`
    (such as `id`), then `moment create NAME`. Cue words exist for English and Indonesian; `selection` says when none were used.
12. For a stream or a game, `moment create NAME --signals words,loudness,scene` adds loud peaks and changes of the picture, and
    `--chat FILE` (yt-dlp's live_chat.json, or one message a line with its time first) adds chat spikes. A signal that cannot be read
    is a note in `signal_notes`, not a failure. `CHAT_INVALID` (exit 2) means the chat file is over 1 GiB, or none of its lines is a
    chat message in a form Trady reads; a path that is not a file is `FILE_NOT_FOUND` (exit 3). Each moment's `signals` says what scored it.

## Commands

- `trady list`: list the recordings in Trady's list
- `trady status`: show the runs that go now and how the last ones ended
- `trady version`: show the version of Trady
- `trady schema`: show every command, exit code and error code as data
- `trady doctor`: check the store, the engines and the models, with the command that gets each missing one
- `trady source add`: add a recording (`NAME PATH`, or one or more paths)
- `trady source list`: list the recordings
- `trady source show`: show a recording with its transcript, moments and clips
- `trady source remove`: take a recording and its records out of Trady's list (files on disk stay)
- `trady transcript create`: make the timed text of a recording with whisper.cpp, locally; a long run
- `trady transcript read`: print the transcript
- `trady transcript remove`: remove the transcript
- `trady moment create`: score the transcript and save the best moments (picks stay); `--signals words,loudness,chat,scene` adds local signals, `--chat FILE` a chat file
- `trady moment add`: pick a moment yourself (`--start SEC --end SEC [--title TEXT]`)
- `trady moment list`: list the moments of a recording
- `trady moment remove`: remove one moment (`ITEM`), the picks (`--picked`) or every moment (`--all`)
- `trady clip create`: cut the moments into clips with captions, each with a `.json` beside it (`--to DIR`, `--style NAME|FILE`, `--captions burn|file|off`, `--frame original|crop|blur` for vertical 9:16, `--heading on|off` with `--heading-text TEXT` and `--heading-for SEC|all` for a line at the top, `--teaser on|off` for the moment's peak before the clip, `--sidecar on|off`, `--overwrite`); a long run
- `trady style list`: list the caption styles
- `trady style show`: show how a caption style looks, built in or in a file
- `trady style export`: write a caption style to a new file (`--to FILE`) that the person changes and gives to `--style FILE`
- `trady clip list`: list the clips of a recording
- `trady engine list`: list the programs Trady needs (ffmpeg, whisper-cli), found or missing, with the command that installs each
- `trady engine test`: run each program once to see that it works
- `trady engine install`: show where a program comes from and the command that installs it here; Trady installs nothing (person only; an agent may add `--dry-run`)
- `trady model list`: list the whisper models, found or missing, with the commands that get each
- `trady model test`: check each whisper model against its SHA-256
- `trady model install`: show how to get a whisper model; with `--from FILE`, check a downloaded one against its SHA-256 and copy it in (person only; an agent may add `--dry-run`)
- `trady agent skill install`: teach Claude Code, Codex, Cursor and Gemini CLI to use Trady (an agent may add `--project` or `--dry-run`)
- `trady agent mcp start`: serve the commands as MCP tools on stdin and stdout; an MCP client starts it (`docs/features/mcp.md`)

Run `trady TYPE VERB --help` or `trady schema TYPE VERB` for the flags of each.

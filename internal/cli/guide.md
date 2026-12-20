# trady guide

trady cuts long recordings into short captioned clips, on your machine.
State is sealed under `~/.trady` (override `TRADY_HOME`). It is not a thin client to trady.efolusi.com.

## For AI agents

1. Run `trady doctor`, then `trady list`.
2. Never prompt: pass every flag. Set `TRADY_AGENT=1` under a pseudo-terminal.
3. Prefer `-o json` when branching on results.
4. Secrets: `trady secret set NAME --from-env VAR`. Never put values on the argv. `secret show --reveal` is for people only.
5. Do not read or rewrite `~/.trady` by hand.

## Typical flow

```bash
trady source add ./episode.mp4 --name ep1
trady project create ep1 --name ep1-cuts
trady source transcribe ep1        # optional: needs ffmpeg, whisper-cli and a model
trady project run ep1-cuts --out ./exports
trady moment list ep1-cuts
trady clip list ep1-cuts
```

With a transcript, `project run` ranks moments with local rules and burns captions in. Without one it uses evenly spaced windows and no captions; the `selection` and `captions` fields say which. `trady doctor` shows which tools are installed.

To choose the moments yourself, read `trady source transcript ep1`, then run `trady moment set ep1-cuts --start 30 --end 62 --title "Why the plan failed"` for each pick and `trady project run` again. A pick is 5 to 180 seconds long, picks may not overlap, and there are at most 8. `project run` cuts exactly your picks. `trady moment set ep1-cuts --clear` goes back to scoring.

`trady guide install` writes the trady skill for Claude Code, Codex, Cursor and Gemini CLI. A person runs it. An agent may run `trady guide install --dry-run` to see what it would write, or `trady guide install --project` from the project folder it works in. From the home folder `--project` is the home-wide install, and it stops with `NEEDS_PERSON`.

trady makes no network calls and downloads nothing. If a tool or model is missing, tell the human; do not install it yourself.

## Safety

- Agent never sees vault values (`[hidden]`).
- Destructive or reveal actions that need a person stop with `NEEDS_PERSON`.
- `trady schema COMMAND` gives the exact usage lines.

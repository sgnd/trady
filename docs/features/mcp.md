# MCP server

`trady agent mcp start` serves Trady's commands as tools to an AI agent
over the [Model Context Protocol](https://modelcontextprotocol.io) (MCP).
The agent's MCP client starts it and talks to it on stdin and stdout. It
listens on no port and makes no network call. Its `source_add` takes only
an absolute path, so it never adds a link ([links.md](links.md)).

Each tool is one Trady command, and its result is that command's own JSON
envelope ([output.md](output.md)): an agent that knows `trady ... -o json`
knows the tools.

## Add Trady to your MCP client

Install Trady first ([install.md](install.md)), then find its full path
with `command -v trady` (on Windows, `where trady`). An app started from
the Dock or the Start menu does not read your shell's `PATH`, so give the
full path to `trady`, and give a `PATH` that holds ffmpeg and whisper-cli:
Trady looks for them there. Without them, a tool answers `ENGINE_MISSING`.

### Claude Code

```bash
claude mcp add trady -- trady agent mcp start
claude mcp add --scope user trady -- trady agent mcp start   # in every project
```

Claude Code starts it from your shell, with its `PATH`.

### Claude Desktop

Open Settings, Developer, Edit Config, and add Trady to
`claude_desktop_config.json` (macOS:
`~/Library/Application Support/Claude/`, Windows: `%APPDATA%\Claude\`):

```json
{
  "mcpServers": {
    "trady": {
      "command": "/opt/homebrew/bin/trady",
      "args": ["agent", "mcp", "start"],
      "env": { "PATH": "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin" }
    }
  }
}
```

Put your own path of `trady` in `command`, and the folders of ffmpeg and
whisper-cli in `PATH`. Restart Claude Desktop.

### Other MCP clients

A client that starts local (stdio) servers needs the command
`trady` with the arguments `agent mcp start`. Cursor reads the same
`mcpServers` block as Claude Desktop from `~/.cursor/mcp.json`; Codex reads
it from `~/.codex/config.toml`:

```toml
[mcp_servers.trady]
command = "trady"
args = ["agent", "mcp", "start"]
```

`trady agent mcp start --dry-run` lists the tools it would serve and
serves nothing.

## Tools

A tool is named after its command, with `_` for the spaces: `source add`
is `source_add`. It serves every command an AI agent may run
(`trady schema` says which), except `agent mcp start` itself and `agent
skill install`. `config set links on` stops with `NEEDS_PERSON` over MCP.

| Tools | Commands |
|---|---|
| `list`, `status`, `version`, `schema`, `doctor` | Trady itself |
| `source_add`, `source_list`, `source_show`, `source_read`, `source_remove` | Recordings |
| `transcript_create`, `transcript_import`, `transcript_read`, `transcript_export`, `transcript_remove` | Transcripts |
| `moment_create`, `moment_add`, `moment_list`, `moment_export`, `moment_remove` | Moments |
| `clip_create`, `clip_list` | Clips |
| `style_list`, `style_show`, `style_export`, `engine_list`, `engine_test`, `engine_install`, `model_list`, `model_test`, `model_install` | Styles, programs and models |

The arguments of a tool are its command's flags and words:

| Command line | Tool argument |
|---|---|
| `NAME`, `ITEM`, `PATH` | `name`, `item`, `path` (strings) |
| `[NAME...]`, `[COMMAND...]` | `names`, `command` (lists of strings) |
| `--dry-run`, `--yes`, any flag without a value | `dry_run`, `yes`: true or false |
| `--limit N`, `--offset N` | `limit`, `offset`: whole numbers |
| `--start SEC`, `--end SEC` | `start`, `end`: seconds |
| any other flag | its name without `--`, a string: `to`, `frame`, `wait` |

`source_add` adds one recording a call: `name` and `path` are both
needed. A path (`path`, `to`, `from`, and a style file in `name` or `style`) is an absolute path: the server's working
folder is the client's choice, not the agent's. `tools/list` gives each
tool's input schema, and `trady schema TYPE VERB` the meaning of each
flag.

## Long runs

`transcript_create` and `clip_create` start a run, as their commands do
([clips.md](clips.md#long-runs)). A call waits for the run as long as
`wait` says, 30 seconds when not given (a call that starts a run or reads
one with `attach`): less than the minute of the
command line, so the answer comes before a client gives up on the call. A
run still going ends the call with `RUN_WAIT_TIMEOUT`; the envelope holds
the run's ID (`data.run`) and `data.next_from`. Call the same tool again
with `name`, `attach` (the ID) and `offset` (the `next_from`) to read on;
`status` lists every run.

The server answers one call at a time. A client may stop a call with
`notifications/cancelled`: the call ends and gets no answer, and a run it
started goes on in its worker, for `attach` or `stop` later. A call with
`attach` and `stop` stops a run, and one with `attach` and `remove` removes
its log and record; neither waits, so they take no `wait`.

## Errors

| What went wrong | What the client gets |
|---|---|
| The command failed | A tool result with `isError: true`. The envelope (as text, and as `structuredContent`) has `error.code` and `error.hint`; `trady schema` gives each code's exit code ([output.md](output.md#exit-codes)) |
| An argument that does not fit the tool's input schema: an unknown name, a wrong type, a missing `name`, a path that is not absolute | A tool result with `isError: true` and the envelope of the tool's command with `error.code` `USAGE`, so the agent can fix the call. The command did not run |
| `model_install` with a `from` that is missing, is not a regular file or is not the model | A tool result with `isError: true` and `error.code` `MODEL_CHECKSUM_MISMATCH`, with the same message in each case; nothing is copied. `trady model install` on the command line says which it is |
| Trady failed inside a call (a bug) | A tool result with `isError: true` and `error.code` `ERROR`; the server goes on |
| No tool of that name, or `arguments` that are not an object | A JSON-RPC error `-32602`; its `data` holds Trady's code `USAGE`, the hint and exit 2 |
| A request whose `id` is not a string or a number, or that has no `"jsonrpc": "2.0"` or no method | A JSON-RPC error `-32600` |
| A method the server lacks (`resources/list`, `prompts/list`) | A JSON-RPC error `-32601` |
| A line that is not JSON | A JSON-RPC error `-32700` |

## Safety

- A call is always an AI agent's: `NEEDS_PERSON` and `CONFIRM_REQUIRED`
  (exit 6) stop it as they stop an agent on the command line. Removing
  more than 3 moments at once needs `yes`, which the agent adds only after
  the person agreed.
- The tools check paths, names and files the way their commands do, by
  running the same code. `clip_create` never replaces a file that Trady
  did not make.
- No tool takes the store's passphrase. With a passphrase store, the
  person sets `TRADY_VAULT_PASS` in the `env` of the client's config, or
  in the shell that starts the client; with the keychain or `store.key`
  ([store.md](store.md)) nothing is needed.
- The server reads at most 1 MiB a message. A longer one ends the server
  with exit 1 and a line on stderr.

## What it speaks

MCP over stdio: one JSON-RPC 2.0 message a line, UTF-8. It answers
`initialize`, `ping`, `tools/list` and `tools/call`, and offers no
resources and no prompts. It speaks the MCP versions 2025-11-25,
2025-06-18, 2025-03-26 and 2024-11-05, and answers a client that asks for
another with 2025-11-25. stdout carries only JSON-RPC messages.

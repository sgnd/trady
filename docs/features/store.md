# Local store

Data directory: `~/.trady` (override with `TRADY_HOME`). trady makes it
open to your own user only: mode 0700, and on Windows an access list with
your account alone, which what trady makes in it inherits. A folder that
is there already is left as it is. `trady doctor` warns when other users of
the computer may open it, and says what to do.

| File | Role |
|------|------|
| `store.db` | Sealed-row store (AES-256-GCM via `sealrow` / `sealdb`; pure Go file backend) |
| `store.key` | Master key when not using keychain or passphrase |
| `store.lock` | Held while one trady process reads or writes `store.db`; another waits up to 30 seconds, then stops with `STORE_BUSY` |
| `store.db.v<N>.bak` | The version N store, kept when trady upgraded it |
| `runs/` | One folder per long run (0700) with its log (0600); see [clips.md](clips.md#long-runs) |
| `models/` | Whisper models that `trady model install --from` checked and copied in (0600) |
| `exports/` | Default clip export directory under the home |

## Key modes

trady picks the first that applies when it creates the store:

| Mode | When | Notes |
|---|---|---|
| `passphrase` | `TRADY_VAULT_PASS` is set | 256 random bits as a generator writes them; the key comes from scrypt (N = 2^17) |
| `keychain` | macOS, and `TRADY_KEYCHAIN` is not `off` | The key lives in the Keychain |
| `keyfile` | Otherwise (CI, Linux, Windows) | The key lives in `store.key` |

`trady doctor` prints `key_mode`.

### The keychain key

trady never replaces a keychain item. When the keychain already holds a
store key for this home but the home has no `store.db` (the file was
moved, or is not back from a backup yet), trady makes no new store and
stops with `STORE_KEY_EXISTS`: a new key would mean the old store and its
`.bak` copies never open again. Put the `store.db` back, or, to start a
new store on purpose, remove the item first; the message names it:

```sh
security delete-generic-password -s "trady vault ..." -a trady
```

### The passphrase

A new store takes as its passphrase only a value a generator made: 64 hex
characters, 43 base64url characters without padding, or 52 base32
characters without padding. Anything else, such as a phrase a person made
up, is refused with `STORE_PASSPHRASE_INVALID`, and no file is written.
To make one:

```sh
openssl rand -hex 32
```

Keep it in a password manager: without it the store does not open.
trady passes `TRADY_VAULT_PASS` only to its own worker of a long run;
ffmpeg, ffprobe, whisper-cli and the macOS `security` tool run without it.

A store that an older trady made with a passphrase a person chose still
opens. `trady doctor` warns about it, because a copy of `store.db` can be
opened by guessing that passphrase. This trady has no command yet that
moves such a store to a new key. To start a store with a key trady makes,
unset `TRADY_VAULT_PASS` and set `TRADY_HOME` to a new folder; the records
of the old store stay in the old folder.

## Version

`store.db` keeps the version of its records in its meta, as `version`.
`trady schema` prints the version this trady writes (`store_version`).

The file itself has a format too (`format`). Format 2 keeps an HMAC over
the meta and the list of records, so a change made outside trady is
refused with `STORE_DAMAGED` ([SECURITY.md](../../SECURITY.md) says what
is noticed and what is not). A format 1 file, from a trady before this
check, opens as it is; the first change trady writes turns it into
format 2.

| Version | Records |
|---|---|
| 1 | Moments, clips and jobs hang on a project, and a project on a source. A store without a `version` is version 1. |
| 2 | Moments, clips and jobs hang on their source. There are no projects. |
| 3 | The jobs are runs, each with a run ID: what its worker does and how it ended. |

The first time a newer trady opens an older store, it brings the records
to its own version in one write, and keeps the old file beside it first
(`store.db.v1.bak` for a version 1 store, mode 0600).

Keep `store.db.v1.bak` if you may go back to v0.0.1, or need the secrets
v0.0.1 stored in it (below); delete it otherwise. A `store.db.v2.bak`
comes from a build of trady that was never released, and you may delete
it once the new version works. A
store from a newer trady is refused with `STORE_NEWER` before its key is
looked for, and the file is left as it was.

## Secrets kept by v0.0.1

The `secret` commands are gone. The upgrade does not delete the secrets
v0.0.1 stored: they stay sealed in `store.db`, where no command of this
trady reads them, and in `store.db.v1.bak`. `trady doctor` says how many
are left and whether `store.db.v1.bak` is there; it names none of them.
To read one, go back to v0.0.1 as below and run
`trady secret show NAME --reveal`.

This trady has no command that removes them. A command for a person to
remove them from `store.db` is planned for a later minor release. Until
then, deleting `store.db.v1.bak` removes that copy, and also the way back
to v0.0.1.

## Going back to v0.0.1

v0.0.1 refuses a store this trady has written ("store made by a newer
trady"). To go back:

1. Stop every trady that is running.
2. Copy `store.db.v1.bak` over `store.db` in the same folder. The key does
   not change in an upgrade, so `store.key`, the keychain entry or the
   passphrase still opens it.
3. Install v0.0.1.

What this trady did after the upgrade (new moments, clips and runs) is not
in the copy. The next newer trady upgrades the store again.

On macOS the store key goes to the keychain through `security -i`, so it is
never on a command line.

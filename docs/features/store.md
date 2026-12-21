# Local store

Data directory: `~/.trady` (override with `TRADY_HOME`), mode 0700.

| File | Role |
|------|------|
| `store.db` | Sealed-row store (AES-256-GCM via `sealrow` / `sealdb`; pure Go file backend) |
| `store.key` | Master key when not using keychain or passphrase |
| `store.db.v1.bak` | The version 1 store, kept when trady upgraded it |
| `exports/` | Default clip export directory under the home |

## Key modes

trady picks the first that applies when it creates the store:

| Mode | When | Notes |
|---|---|---|
| `passphrase` | `TRADY_VAULT_PASS` is set | At least 15 characters; the key comes from scrypt |
| `keychain` | macOS, and `TRADY_KEYCHAIN` is not `off` | The key lives in the Keychain |
| `keyfile` | Otherwise (CI, Linux, Windows) | The key lives in `store.key` |

`trady doctor` prints `key_mode`.

## Version

`store.db` keeps the version of its records in its meta, as `version`.
`trady schema` prints the version this trady writes (`store_version`).

| Version | Records |
|---|---|
| 1 | Moments, clips and jobs hang on a project, and a project on a source. A store without a `version` is version 1. |
| 2 | Moments, clips and runs hang on their source. There are no projects. |

The first time a newer trady opens an older store, it brings the records
to its own version in one write, and keeps the old file beside it first
(`store.db.v1.bak`, mode 0600; delete it once the new version works). A
store from a newer trady is refused with `STORE_NEWER` before its key is
looked for, and the file is left as it was.

On macOS the store key goes to the keychain through `security -i`, so it is
never on a command line.

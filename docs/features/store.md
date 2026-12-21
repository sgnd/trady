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

## Secrets kept by v0.0.1

The `secret` commands are gone. The upgrade does not delete the secrets
v0.0.1 stored: they stay sealed in `store.db`, where no command of this
trady reads them, and in `store.db.v1.bak`. To read one, go back to
v0.0.1 as below and run `trady secret show NAME --reveal`.

## Going back to v0.0.1

v0.0.1 does not check the version of a store, so it opens a version 2
store without refusing it and finds no projects in it. To go back:

1. Stop every trady that is running.
2. Copy `store.db.v1.bak` over `store.db` in the same folder. The key does
   not change in an upgrade, so `store.key`, the keychain entry or the
   passphrase still opens it.
3. Install v0.0.1.

What this trady did after the upgrade (new moments, clips and runs) is not
in the copy. The next newer trady upgrades the store again.

On macOS the store key goes to the keychain through `security -i`, so it is
never on a command line.

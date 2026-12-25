# Security

Trady holds local records of your recordings, transcripts, moments and
clips (a sealed store under `~/.trady`). A security bug can expose that data
to an AI agent or another user of the same machine.

## Report a problem

Please don't open a public issue for a security problem. Report it privately:

1. Open the [Security tab](https://github.com/sgnd/trady/security) of this repo.
2. Click **Report a vulnerability**.

Include what you found, how to reproduce it, and what an attacker could do.
You get an answer within a week. Once it is fixed, a new release says what
changed.

## What counts

- Reading the store's records or key without the key's owner (JSON output, errors, logs).
- An AI agent running a command that should stop with `NEEDS_PERSON`.
- Tampering with `~/.trady` that goes unnoticed.
- Changing `TRADY_HOME` for an agent without a person's yes.

## What the store notices

Each record in `store.db` is sealed with AES-256-GCM, bound to its ID,
type and version. The file also keeps an HMAC-SHA256 over its index: the
meta (such as the store version and key mode) and the ID, type, version,
time and a hash of every record, in order. Both keys come from the store's
key. So Trady refuses, with `STORE_DAMAGED`, a store in which any of these
was changed outside Trady:

- a record's content;
- a meta field;
- a record removed, added or moved;
- an older copy of one record put back.

It does not notice an older copy of the whole `store.db` put in place of
the current one, such as a backup or a `store.db.v<N>.bak`: that is a store
Trady wrote. A store written by a Trady before this check (file format 1)
has no HMAC; it opens, and the first change Trady writes adds it.

## Supported versions

Only the newest release gets fixes. For production use, install a release
(`install.sh`, Homebrew, Scoop or the Releases page), not an untagged
`main` build.

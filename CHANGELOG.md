# Changelog

All notable changes are listed here, newest first. Versions follow
[Semantic Versioning](https://semver.org), and the format follows
[Keep a Changelog](https://keepachangelog.com).

Below 1.0.0, a patch release (`0.0.x`) has only fixes, tests and docs, and
a minor release (`0.x.0`) adds a feature or changes existing use. Many
changes go into one release; not every merge gets a tag.

## [Unreleased]

## v1.9.0 - 2027-01-01

### Added

- `clip create` names every file it wrote by its full path: a `files` list in JSON and `wrote PATH` lines in text, also when a run is read back with `--attach`. A run that was stopped, failed partway or was lost names the files it finished too; a run that was killed may miss its last clip in the list. The default folder stays `~/.trady/exports/<recording ID>/`.
- The MCP tools `engine_install` and `model_install`. An agent may now run `engine install` and `model install`, which used to stop with `NEEDS_PERSON`: the first only prints a command, and the second takes only a file that matches the size and SHA-256 Trady knows. Over MCP, `model_install` answers `MODEL_CHECKSUM_MISMATCH` for a path that is missing, is not a regular file or is not the model; the command line says which it is. `trady schema` gives both commands the tier `change` (was `person`), and `model install --from` has a new JSON field `bytes`, the most it writes.
- Install steps for a Mac without Homebrew, steps to uninstall, and how to use a larger whisper model with `TRADY_WHISPER_MODEL`.

### Changed

- More callers count as an AI agent where a person is needed (`config set links on`, `moment remove` of more than 3 moments without `--yes`, and `agent skill install` for the home folder): any of the listed agent variables when it is set, whatever its value, an ssh login from the same computer, and now stderr, not only stdin, that is not a terminal. [output.md](docs/features/output.md) has the list. For the first two, a person whose stdin or stderr is not a terminal is asked at the terminal device; with no such device, or no answer at it, the command stops with `NEEDS_PERSON` (exit 6) and says which. For `moment remove` that was `CONFIRM_REQUIRED` (exit 6), which an agent still gets.
- `trady --help` fits the width of the terminal (or `COLUMNS`). Its examples run as pasted in sh, bash and zsh, and the next steps of `source add` and `source show` quote a name with a space.
- `clip create --dry-run` lists the files the run writes: with a saved transcript, no `.srt` for a moment without speech, and the `.srt` of an audio recording with a teaser. Without a saved transcript it lists each `.srt` the run may write. A file of yours at the `.srt` name of a clip without speech no longer stops the run with `FILE_EXISTS`.
- `clip create` checks its folder before a run starts: `--to` that names a file is refused with `USAGE` (exit 2), and a folder Trady cannot make with `WRITE_FAILED` (exit 1). Both used to end in the run with `RENDER_FAILED` (exit 1).
- `source add` answers `FILE_NOT_FOUND` (exit 3) for a file Trady may not open, also without ffprobe, and for anything that is not a regular file, such as a named pipe or `<(...)`. It answers `ENGINE_FAILED` (exit 1) when ffprobe does not start or crashes. With ffprobe, a file it may not open and an ffprobe that crashed used to read as `FILE_UNSUPPORTED` (exit 2); a named pipe could be added. When ffprobe takes too long, the file is still added with a note.
- `--attach ID --stop` gives the `result` of a stopped `clip create`, with its `files`, when the run had recorded one. When the store did not take that the run was stopped, it answers with the store's own code, such as `STORE_BUSY` (exit 8), or `WRITE_FAILED` (exit 1); it used to report success.
- The text of `config get`, `doctor` and `status` shows times on one clock, local time with its zone. JSON is unchanged.
- `install.sh` always ends with the version as text.

### Fixed

- On Windows, a write to the store failed when another program, such as a virus scanner or `trady doctor`, had the store file open, and a run that had finished could then be reported as lost (`RUN_PROCESS_MISSING`). Trady now tries again for about 2 seconds. On every system, a result that still cannot be written is named in the run's log.
- With a store that opens with a passphrase, commands no longer stop with `STORE_BUSY` on a busy computer because a run kept working out the key again.
- The ffmpeg install line for macOS is the same everywhere: `ffmpeg-full`, which can burn in captions, with its `PATH` line.
- A path with a line break stays on one line in the text of `clip create`, shown as `\n`.
- Clearer wording: which of whisper-cli and the model is missing, one item is singular, a dry run of `config set` says only what it would do, and `doctor` counts its warnings in the last line.

## v1.8.0 - 2026-12-30

### Added

- New error code `FILE_UNSUPPORTED` (exit 2): `trady source add` checks with ffprobe that a file has sound or a picture, and refuses one that has neither or that ffprobe cannot read, before any file is added. Without ffprobe, or when ffprobe takes too long, the file is added as before, with a note.

### Changed

- `trady moment create` keeps the ID and the clip records of a window it scores again, and keeps picked moments with their clips. Scored moments that are not made again go, with their clip records; the clip files stay on disk. The result counts them in `clip_records_dropped`; in `--dry-run`, `replaced` now counts only the scored moments that would go, not every scored moment.
- A window chosen without a transcript (a blind window) has no score and the category `none`: `moment list` shows `-`, and the output says it was not analysed. It used to get a made-up score.

### Fixed

- `clip create` no longer says `teaser: on` or `heading: on` for clips that have none: the result counts the clips without a teaser (`teaser_note`) and without a heading (`heading_note`, also when ffmpeg lacks libass).
- `clip create --dry-run` makes the same transcript and whisper check as the run, so it no longer promises captions and an `.srt` the run will not write. Changed output: its `captions` field can now read `off: <reason>` besides `burn`, `file` and `off`.
- `moment remove` says that clip records go and the clip files stay.
- `source add` opens the store before it checks the files, so a wrong passphrase is reported as `STORE_PASSPHRASE_INVALID`.

## v1.7.1 - 2026-12-30

### Fixed

- A moment found on a chat spike (`moment create --signals chat`) is named after the spike and its window placed around it: the 10-second chat count is clamped, so the seconds around a spike tie at the top, and the first of them, a few seconds early, used to name the moment. The middle of such a flat top is taken now; a peak without a tie keeps its own second.
- Cutting a clip with a teaser from a recording that has a picture but no sound joins the two parts as picture only, instead of asking ffmpeg for a sound stream that is not there (ffmpeg stopped with exit 234). Trady does not reach this case today: a teaser needs word times from the sound.
- A heading keeps `<`, `>` and a backslash from its title as plain characters; they used to be dropped. Style blocks such as `{\an8}` and braces are still dropped, and a backslash gets an invisible word joiner after it, so `\N` in a title stays text.

### Changed

- `--heading-for` help, the `--dry-run` text and the docs say the heading stands from where the moment starts (after a teaser, when the clip has one), and `all` is the whole moment; they used to say the start of the clip and the whole clip. What a clip shows is the same.

## v1.7.0 - 2026-12-28

### Added

- `trady clip create --loudness on` brings the sound of each clip to one level with ffmpeg's one-pass `loudnorm=I=-14:TP=-1.5:LRA=11,aresample=48000` (-14 LUFS), on the joined sound when the clip has a teaser. Off by default: clips cut without it, and runs started before it, sound as before. The result and `--dry-run` say `loudness` (`on` or `off`); the sidecar `.json` gains `loudness`, the filter, when the clip has it.

## v1.6.0 - 2026-12-27

### Added

- Links: `trady source add [NAME] LINK` adds the one video of a YouTube or TikTok link (`youtube.com/watch?v=`, `/shorts/`, `/live/`, `youtu.be/`, `tiktok.com/@user/video/`). Trady does not fetch it itself: it runs the yt-dlp you installed (2026.10.26 or newer) as a separate program, with a fixed argument list (no cookies, no logins, no yt-dlp config files or plugins, one video, no live stream, at most 4 hours, 1080p when the site offers it, 4 GiB and 60 minutes) and only a short list of your environment variables. The video goes into a new folder, `~/.trady/sources/<id>/source.<ext>`; the name is only the label. `--keep-info` also keeps yt-dlp's info file, cut to title, uploader, date, length, chapters, language and link, and the subtitles. The result and `--dry-run` show the whole call. See `docs/features/links.md`.
- `trady config get [KEY]` and `trady config set KEY VALUE`, with one setting: `links`, off by default. `trady config set links on` asks a person at a terminal to type `fetch links`; an AI agent, a call without a terminal and a call over MCP get `NEEDS_PERSON`. `doctor` shows `links` with when and how it was set.
- `trady source remove NAME` of a recording fetched from a link also removes the folder Trady made for it (`~/.trady/sources/<id>/`), after checking that the path is exactly such a folder; the result names it in `folder_removed`. A recording you added from a file keeps its file, as before.
- New error codes: `LINK_INVALID` (exit 2), `LINKS_ON_REQUIRED` (exit 6), `LINK_FETCH_FAILED` (exit 1, with yt-dlp's cleaned output in `data.engine_output`).
- `trady engine list`, `engine test` and `engine install` know yt-dlp. `engine test` without names counts a missing yt-dlp only when links are on.

### Changed

- Nothing changes for you unless you run `trady config set links on`. With links off, Trady fetches nothing and never runs yt-dlp to fetch (`engine test` only asks an installed yt-dlp for its version), and `source add` of a file works as before.
- The `network` line of `trady doctor`, the root help and the privacy docs say "Trady has no network code"; with links on, doctor says what goes where. `doctor` has a new `links` field.
- The MCP server serves `config_get` and `config_set`; `source_add` gets `keep_info`, and takes only an absolute path, so it never adds a link.

## v1.5.0 - 2026-12-27

### Added

- Four more built-in caption styles: `karaoke` (big white capitals, two a line, each word turns green the moment it is spoken, in the middle), `boxed` (dark words on a white box that fill with red), `lower-third` (plain white words at the bottom left, the heading on a blue bar) and `minimal` (small plain words with a thin outline). `trady clip create NAME --style karaoke` picks one; `highlight` stays the default.
- Style files: a caption style is a small JSON file that sets the look of the captions and of the heading, and how long the heading stands (`heading.for_sec`) and fades (`heading.fade_ms`). The built-in styles are such files inside Trady. `trady style export NAME --to FILE` writes one to a new file (never over a file); `trady style show FILE` checks a file; `trady clip create NAME --style FILE` cuts with it. A value of `--style` that ends in `.json`, or holds a `/` or `\`, is a file. A file is read strictly: one regular file of at most 64 KiB holding one JSON object, every key there once and spelt as shown, no other key, each value in its range, and a font is a font name, never a path. A broken file stops with the new error code `STYLE_INVALID` (exit 2) before a run starts; a missing one with `FILE_NOT_FOUND` (exit 3). The example and every key are in `docs/features/captions.md`.
- The result and `--dry-run` of `clip create` name the style file in `style_file`, and the clip's sidecar `.json` names it, without its folder, in `captions.style_file` (its contract stays 1).
- The MCP server serves `style_export`; a style file given to a tool is an absolute path.

### Changed

- `trady style list` and `trady style show` give every key of a style file: besides the keys they gave, `format`, `bold`, `capitals`, `highlight`, `outline_width`, `box` and `heading`. `style show` takes a style file as well as a name, and gives `file` for one. The value word of `--style` is `STYLE` in the help and `trady schema` (it was `NAME`).
- Without `--style` your clips are cut as before: `highlight` draws the same captions and the same heading, byte for byte. Without `--heading-for`, the heading stands for the style's `heading.for_sec`, which is 3 seconds in `highlight`, as before.

## v1.4.0 - 2026-12-27

### Added

- `trady moment create --signals LIST` scores moments with optional local signals besides the words, joined by commas: `words` (the transcript, the default), `loudness` (loud peaks such as laughter, shouting and applause, from one ffmpeg run with `ebur128`), `chat` (spikes in a chat file) and `scene` (changes of the picture, from one ffmpeg run with `scdet`). Each signal is read per second, turned into a part from 0 to 1 against the recording's own usual level, and adds up to 15 (loudness), 20 (chat) or 10 (scene) points to a window's word score. No model and no network.
- `trady moment create --chat FILE` reads a chat file you already have beside the recording and turns the chat signal on: yt-dlp's `live_chat.json` (a chat replay, or a chat saved while the stream was live), or a text file with one message a line that starts with its time (`12.5`, `1:02:03` or `[0:01:23]`). Only the times are read, as counts per second; no name and no text is kept. Broken lines are skipped and counted. A file over 1 GiB, or one in no form Trady reads, stops with the new error code `CHAT_INVALID` (exit 2).
- With signals, each scored moment has `signals`: what each one added (`signal`, `part`, `points`), also in the clip's sidecar `.json` (its contract stays 1). The result of `moment create` has `signals` (what scored the moments) and `signal_notes`: a signal that cannot be read (no ffmpeg, no sound, no picture, no reading from ffmpeg, no message in the recording's time) is a note, not a failure. The scene signal reads scdet's lines under both names ffmpeg gives them (`[scdet @` in ffmpeg 8, `[Parsed_scdet_0 @` in ffmpeg 9); tested with ffmpeg 8.0.1 in CI and 9.1 locally. Without a transcript, the moments sit on the peaks of the signals instead of evenly spaced windows.

### Changed

- Your existing moments and clips do not change. Without `--signals` and `--chat`, `moment create` scores as before, with the same moments, scores and result; `clip create` scores by the words as before. Saved moments keep their scores until `moment create` runs again; when `clip create` makes a missing transcript, it scores the moments again by the words, which replaces moments scored with signals.

## v1.3.0 - 2026-12-27

### Added

- `trady transcript create --language CODE` names the language of the speech instead of letting whisper.cpp find it: one of the 100 codes whisper.cpp knows, such as `en` or `id`, or `auto`, the default. Trady passes it to whisper-cli as its own argument after `-l`; any other value is a `USAGE` error (exit 2) and starts no run. `--dry-run` names the language and keeps it in the run's `flags`.
- A transcript keeps its language in a new `language` field (in `transcript read` and the result of `transcript create`): the one given, else the one whisper.cpp found. A transcript made before this has none.
- `moment create`, and the scoring and teasers of `clip create`, use the cue words of the transcript's language. New: an Indonesian list of Trady's own (opinion and contrast, question words, steps and numbers, story openers, superlatives; no connectors or everyday emphasis such as `tapi`, `terus` or `banget`; a word also counts with `-nya`, `-lah`, `-kah` or `-pun`). A language without a list is scored by the rules that need no words (questions, exclamations, numbers, speech pace): `selection` and the `note` of `transcript create` say so.

### Changed

- English scoring is unchanged: a transcript in English, or one without a language, gets the same moments and scores as in v1.2.0. A transcript that whisper.cpp found to be in a language other than English or Indonesian is now scored without the English cue words.

## v1.2.0 - 2026-12-26

### Added

- `trady clip create --heading on` draws the moment's title as a heading at the top of each clip for the moment's first 3 seconds (after a teaser, so the teaser shows none), in the caption style's font and colours, in a box, burned in with libass in the same ffmpeg run. `--heading-text TEXT` gives every clip the same text instead, and `--heading-for SEC` (1 to 60) or `all` says how long it stands; either turns the heading on. In a vertical frame it stands 12% of the height below the top. A moment without a title of its own (a pick without `--title`, an even fallback window) gets no heading: its clip gets a note, and the result's `heading_note` counts them. A recording without a picture stops with the new error code `HEADING_UNSUPPORTED` (exit 2). Off by default.
- `trady clip create --teaser on` plays the moment's strongest 2 to 3 seconds of speech before each clip, chosen from the transcript's word times by the rules moments are scored with, in the same ffmpeg run (the two spans are joined with `concat`). A moment without such speech is cut without one, with a note in `clip list`. Off by default.
- The result and `--dry-run` of `clip create` say `heading` and `teaser` (`on` or `off`); `--dry-run` adds `heading_text`, `heading_for` and the ffmpeg `graph` of a teaser. The sidecar `.json` gains `heading` (text, start, end, burned) and `teaser` (its span in the recording) when a clip has them; its contract stays 1.

## v1.1.0 - 2026-12-26

### Added

- `trady agent mcp start` serves Trady's commands as MCP tools to an AI agent on stdin and stdout (JSON-RPC 2.0, MCP versions 2025-11-25 back to 2024-11-05). It listens on no port and makes no network call. Each tool is a command an agent may run (`source_add` is `source add`); its input schema comes from the command's flags and words, and its result is the command's own JSON envelope, run through the same code as the command line. A failed command, an argument that does not fit the schema (code `USAGE`) and a failure inside Trady (code `ERROR`) are tool results with `isError` and the command's envelope; an unknown tool is a JSON-RPC error `-32602`. `transcript_create` and `clip_create` wait 30 seconds unless `wait` says otherwise, and return the run's ID for `attach`; `attach` with `stop` or `remove` stops a run or removes it, without a wait. No tool takes the store's passphrase. `--dry-run` lists the tools. The page [MCP server](docs/features/mcp.md) has the config for Claude Code, Claude Desktop, Cursor and Codex.
- `trady clip create` writes a JSON file beside each clip (`3f2a9c1d.json` beside `3f2a9c1d.mp4`) with the recording, the moment (ID, title, category, score, picked), the start and end, the frame and size, the captions (mode, style, burned, the `.srt`) and the words spoken in the clip, and the Trady version. `--sidecar off` writes none. It never goes over a file Trady did not make, and `--overwrite` replaces one Trady wrote. The clip record names it (`sidecar`), and the result and `--dry-run` say `sidecar`.
- `trady clip create NAME --frame crop|blur` cuts vertical 9:16 clips at 1080x1920 with one ffmpeg filter, without a model: `crop` fills the frame from the middle of the picture, and `blur` puts the whole picture over a blurred copy of itself. A recording stored with wide pixels (1440x1080 shown as 16:9) keeps its shape. Captions are drawn on the vertical picture, a quarter of the height above the bottom. `--frame original`, the default, keeps the recording's frame as before. The result and `--dry-run` name the frame and the clip size, and `--dry-run` shows the ffmpeg filter. A recording without a picture stops with the new error code `FRAME_UNSUPPORTED` (exit 2).
- `brew install sgnd/tap/trady` on macOS and Linux. The release workflow writes the formula from the `checksums.txt` of every release that is the highest version, checks it, and pushes it to sgnd/homebrew-tap.
- `scoop bucket add sgnd https://github.com/sgnd/scoop-bucket`, then `scoop install sgnd/trady`, on Windows amd64 and arm64. The release workflow writes the manifest from the same `checksums.txt`, checks it, and pushes it to sgnd/scoop-bucket, whose own check installs it with Scoop on Windows and runs it.

### Changed

- The release workflow refuses, before it builds the release archives, a tag that is not `vX.Y.Z` or `vX.Y.Z-<pre>` and a tag whose commit is not on `main`.
- `install.sh` run on Windows names Scoop and both Windows archives.
- Help, messages, the agent skill and the docs write the product name as Trady. Commands and paths are unchanged.
- The Trady skill names Homebrew and Scoop beside `install.sh`.
- The note on `transcript create` and `clip create` in `trady schema` (field `experimental`) and `--help` (now `Note:`) says what CI checks on Windows: the long run's worker with a stand-in job, while the cut with ffmpeg and the transcript with whisper-cli are tested on Linux only.

## v1.0.0 - 2026-12-22

### Changed

- The command tree follows komando's: `trady TYPE VERB NAME [ITEM] [flags]` for `source`, `transcript`, `moment` and `clip`, and `trady NOUN [KIND] VERB` for trady's own things. One table in the code is the source of the router, `--help` at every level and `trady schema`. Old names answer "unknown command"; there are no aliases:

  | Was | Now |
  |---|---|
  | `source add PATH --name NAME` | `source add NAME PATH`, or `source add PATH...` |
  | `source transcribe NAME` | `transcript create NAME` |
  | `source transcript NAME` | `transcript read NAME` |
  | `source rm NAME` | `source remove NAME` (also its transcript, moments, clips and runs; files stay) |
  | `project create`, `list`, `get`, `status` | gone: moments and clips hang on the recording; `source show NAME`, `status` |
  | `project run NAME --out DIR` | `clip create NAME --to DIR` |
  | `project rm` | `moment remove NAME --all` |
  | `moment set NAME --start --end --title` | `moment add NAME --start SEC --end SEC --title TEXT` |
  | `moment set NAME --clear` | `moment remove NAME --picked` |
  | `job list`, `job get` | `status` |
  | `guide install` | `agent skill install` |
  | `guide`, `help` | `--help` or `-h` on any command, the skill, `trady schema` |

- Error codes follow komando's `<SUBJECT>_<OUTCOME>` rule, and the exit codes are komando's: 0, 1, 2, 3, 6, 7 and 8. A missing ffmpeg, ffprobe or whisper-cli is `ENGINE_MISSING` and a missing model `MODEL_MISSING`, both exit 3 (was `TOOL_MISSING`, exit 6, the code komando keeps for a safety stop). `NOT_FOUND` is `SOURCE_NOT_FOUND`, `CONFLICT` is `SOURCE_EXISTS`, `NO_TRANSCRIPT` is `TRANSCRIPT_NOT_FOUND`, and the store's `KEY` and `LOCKED` are `STORE_KEY_FAILED` and `STORE_LOCKED`, exit 1 (were exit 6).
- `trady schema` prints every command with its type, verb, class, tier, what an AI agent may do, its flags and examples, plus the global flags, the exit codes, the error codes and the store version.
- `store.db` keeps a format version. A store without one is version 1; this release writes version 3, where moments, clips and runs hang on their recording and each run has a run ID. Opening an older store upgrades it in one write and keeps the old file as `store.db.v1.bak` (or `.v2.bak`). A store from a newer trady is refused with `STORE_NEWER`. Keep `store.db.v1.bak` if you may go back to v0.0.1 or need the secrets v0.0.1 stored in it; delete it otherwise.
- `transcript create` and `clip create` run in a worker process that keeps going after the command ends. The command waits `--wait` (1 minute; `0` returns at once); a run still going exits 7 with `RUN_WAIT_TIMEOUT`, the run ID first in the result and `next_from`. `--attach ID [--offset N]` reads on and returns the run's own exit code, `--attach ID --stop` stops it with its ffmpeg or whisper-cli, and `--attach ID --remove` removes an ended run. One heavy run works at a time; the next waits. Logs are in `~/.trady/runs/<ID>/` (0700, files 0600), removed once read to the end or after 7 days, never while the run goes. `status` lists the runs (it showed the clip runs before). On Windows the long run is experimental, and `schema` says so. `transcript create` returns a summary; `transcript read` prints the text.
- `clip create` without ffmpeg starts nothing and fails with `ENGINE_MISSING`; before, it kept the moments and marked each clip `skipped`. It never writes over a file: with `--overwrite` it replaces only clips trady made, and any other file stops it with `FILE_EXISTS` (exit 8) before a clip is cut.
- `doctor` says how many secrets of the v0.0.1 `secret` commands are still sealed in `store.db`, and whether `store.db.v1.bak` holds them too. It names none of them.
- `doctor` sums up `engine list` and `model list`. The model hint is a download to the current folder and `trady model install base --from ggml-base.bin`, which checks the file. On a Mac the libass hint is Homebrew's `ffmpeg-full`, with its folder first on `PATH`.
- One trady process reads or writes the store at a time; another waits up to 30 seconds, then stops with `STORE_BUSY` (exit 8).
- The macOS keychain gets 20 seconds: a home folder with no keychain made `source add` hang; now it stops with `STORE_KEY_FAILED` and says what to do.
- `-o text` prints words for every command; in v0.0.1, most commands printed JSON (`source add`, `source rm`, `project create`, `secret set` and others). `-o` with any value but `json`, `text` or `auto` is a usage error.
- `agent skill install` no longer writes `~/.cursor/skills`: Cursor reads `~/.agents/skills`.
- Release headings are `## vX.Y.Z` and the release title is the tag.
- The README quick start uses `trady`, with caption setup for each system.

### Added

- `engine list`, `engine test` and `engine install` for ffmpeg and whisper-cli, and `model list`, `model test` and `model install` for the whisper model. trady downloads nothing: `install` prints the source, size, licence and the exact command for this system, for a person to run. `model install base --from FILE` checks a downloaded file's size and SHA-256 and copies it into `~/.trady/models`; a wrong file is refused with `MODEL_CHECKSUM_MISMATCH` and nothing is copied.
- `style list` and `style show` with the built-in caption style `highlight` (the look word captions had), and `clip create --style NAME`, `--captions burn|file|off` and `--overwrite`.
- `--dry-run` on every command that changes something: it says what would change, sets `meta.dry_run`, and changes nothing.
- `source show`, `transcript remove`, `moment create` (score without cutting), and `moment remove NAME ITEM` to drop one moment before `clip create`. `clip create` cuts the moments a recording has and scores new ones only when it has none.
- `--limit N` on `list`, `source list`, `moment list`, `clip list` and `status`; a cut list sets `meta.truncated`.
- Word-by-word captions. `transcript create` asks whisper.cpp for word times (`-ml 1 -sow`) and keeps them with the transcript. `clip create` burns them in with ffmpeg and libass as an ASS file: up to four words a line, each word fills with colour while it is spoken, sized for the video (portrait or landscape). A transcript made before this release has line times only: its clips keep the old one-line captions, and `transcript create` again gives word by word.
- `doctor` prints the exact next command for each missing tool (ffmpeg, whisper-cli, the model) for macOS, Linux and Windows. It prints them and runs nothing.
- `moment add NAME --start SEC --end SEC [--title TEXT]` records the moments a person or an agent picked (5 to 180 seconds, at most 8, no two overlapping), and `moment remove NAME --picked` removes the picks. `clip create` cuts exactly the picks when there are any, and keeps them across runs.
- `agent skill install` teaches Claude Code (`~/.claude/skills`), Codex, Cursor and Gemini CLI (`~/.agents/skills`), with `--project`, `--dry-run` and a `.bak` of a changed file. It writes the skill that is built into the binary. The home-wide install is a person's to run; an agent may add `--project` (from a project folder, not from the home folder) or `--dry-run`, and gets `NEEDS_PERSON` otherwise.
- `moment remove --picked` and `--all` of more than 3 moments by an AI agent stop with `CONFIRM_REQUIRED` (exit 6). The agent asks the person, then runs it again with `--yes`. A person is not asked.
- `clip list -o json` shows an optional `srt` field on a clip: the `.srt` trady wrote beside it. A clip without one leaves the field out.
- `skills/trady/SKILL.md`, `AGENTS.md` and the README list exactly the commands the binary has; a test fails when they drift.

### Security

- A new store takes as its passphrase (`TRADY_VAULT_PASS`) only 256 random bits as a generator writes them: 64 hex, 43 base64url or 52 base32 characters. Anything else is refused with `STORE_PASSPHRASE_INVALID` (exit 2). The scrypt cost of a new passphrase store is 2^17 (was 2^15), and trady refuses a store whose scrypt cost is not a power of two of at most 2^20. A store made with an older passphrase still opens, and `doctor` warns about it.
- `store.db` keeps an HMAC over its meta and its list of records (file format 2), so a store changed outside trady is refused with `STORE_DAMAGED` (exit 1) and nothing in it is changed. [SECURITY.md](SECURITY.md) says what is noticed and what is not. A store of file format 1 opens, and the first write moves it to format 2; v0.0.1 then refuses it as a store of a newer trady. The upgrade from store version 1 refuses a record that already hangs on a recording, in place of dropping it.
- On Windows, a home folder that trady makes gets an access list with the user's account alone, so a `TRADY_HOME` outside the user folder is not open to other users. `doctor` warns, on every system, when other users may open the home folder.
- `TRADY_VAULT_PASS` goes only to trady's own worker; ffmpeg, ffprobe, whisper-cli and the macOS `security` tool run without it.
- A new store never replaces a store key in the macOS keychain. When the keychain holds one for the home but the home has no store, trady stops with `STORE_KEY_EXISTS` (exit 8). The new key is read back from the keychain before a store is sealed with it.
- ffmpeg and ffprobe read a recording through the file protocol only (`-protocol_whitelist file`).
- `--attach ID --stop` never signals process ID 1, and a worker does only a run that is starting.
- `store.db` is synced to the disk before it replaces the old file, so a power cut leaves the old store or the new one.
- `clip create` cuts each clip, and writes its `.srt`, into a folder of its own beside the clip, then moves them into place. It never writes through a link at a clip's or an `.srt`'s name, and replaces a file there only when `--overwrite` allows it.

### Removed

- `secret set`, `list`, `show` and `rm`, and the vault behind them: no command needs a secret. The store of records stays sealed. Secrets stored by v0.0.1 are not deleted: they stay in `store.db.v1.bak` (and sealed in `store.db`), and v0.0.1 reads them from that copy. [docs/features/store.md](docs/features/store.md) says how to go back to v0.0.1.

### Fixed

- `clip create` without ffmpeg no longer exits 0 with no clip: it fails with `ENGINE_MISSING` (exit 3).
- The `.srt` beside a clip is written only once the cut worked, and a later run that burns the captions in removes the `.srt` an earlier run left.
- A change to `store.db` counts once the file holds it: when only the sync of its folder fails, trady says so, and keeps the change in place of acting as if the write had failed. A new store is made the same way: when the folder does not sync on its first writes, the store keeps its key check and its meta, and the next write syncs the folder again.
- `clip create --overwrite` replaces an `.srt` beside a clip only when the clip record says trady wrote it, so a person's own `.srt` there stops the run with `FILE_EXISTS`. A clip record made before this change names no `.srt`: an `.srt` such a run wrote is then refused too, until it is removed or another `--to` folder is given.
- A recording name that ends in a backslash quotes right in a hint.
- A scored clip no longer starts inside its first word or ends on the next one: its edges move into the pauses of the recording, which ffmpeg's `silencedetect` finds, up to 0.25 s from the speech. Without a pause in the audio a clip starts 0.25 s before its first word, never before the start of the word before it or below 0, and ends at its last word's end, or 0.25 s before the next word when the two touch, never before its own last word starts. Moved edges can change a moment's length by up to 1.5 s. Picks of `moment add` keep their exact times.
- A long stretch of speech with only commas is no longer one transcript segment too long for a 60 s clip: a segment past 15 s ends at its next comma, and one past 30 s at its longest pause. Make the transcript again (`trady transcript create`) to split an older one.
- When scoring falls back to evenly spaced windows, the `selection` note says why: no transcript (or no speech in it), or no 15 to 60 s span that ends on a sentence end. It said "no transcript with speech" in both cases.
- The notes of every release end with a `Rollback:` line: the release to go back to with `TRADY_VERSION`, or for a pre-release to install the latest release.
- An AI agent's `agent skill install --project` gets `NEEDS_PERSON` when the home folder cannot be found or is not there, since it cannot be told apart from the home-wide install then.

## v0.0.1 - 2026-11-18

The first release of trady.

The macOS binaries are not signed or notarized yet, so macOS warns the
first time you run `trady`. To allow it, open System Settings, then Privacy
& Security, and click "Open Anyway" next to the message about trady. Then
run `trady` again.

Known issues:

- `-o text` prints JSON instead of a table for `source add`,
  `project create` and `secret set`.
- CI downloads the whisper tiny model without a hash check. This affects
  only the CI test, never a release file.

### Added

- Sealed local store under `~/.trady` (`TRADY_HOME`), with three key modes:
  passphrase (`TRADY_VAULT_PASS`), keychain, or key file.
- Vault for secrets: `trady secret set NAME --from-env VAR`, plus `list`,
  `show` and `rm`. A value on the command line is refused, and an AI agent
  cannot reveal a value.
- Media flow: `trady source add|list|rm`, `trady project create|list|get|status|run|rm`,
  `trady moment list`, `trady clip list`, `trady job list|get`, `trady list`.
- `trady source transcribe` and `trady source transcript`: local
  transcription with whisper.cpp. `trady project run` burns captions into
  each clip when a transcript exists or can be made.
- `trady project run` picks moments from the transcript: 15 to 60 second
  windows on sentence edges, ranked locally by cue words, questions,
  numbers and speech pace. Without a transcript it uses evenly spaced
  placeholders; the `selection` field says which.
- trady makes no network calls. `trady doctor` says so in a new `network`
  field, and a test keeps network code out of the binary.
- Releases: `make dist` builds an archive per platform and
  `checksums.txt`; a `v*` tag runs every check, then publishes them with
  build provenance. `install.sh` installs the newest release and checks its
  sha256 first.
- `trady doctor`, `trady guide`, `trady schema`, and `-o json` output with a
  stable envelope for AI agents.

### Fixed

- A source or project name that is already taken fails with `CONFLICT`
  (exit 8) instead of making a second record.
- Empty lists are `[]` in JSON, not `null`.
- `trady project rm` also removes the project's moments and clips.
- Running `trady project run` again replaces the last run's moments and
  clips instead of adding more.
- A vault passphrase shorter than 15 characters fails with `KEY` (exit 6).
- `trady secret list` with no secrets gives `[]`, not `null`.
- `trady secret set` hides a value typed at a terminal.
- Secret names are 1 to 64 letters, digits, `_`, `-` or `.`; others fail
  with `USAGE`.
- `trady clip export` is gone: it only repeated `trady clip list`.
- Help text and `trady schema` print the same usage lines, from one list.
- Docs, help text and comments: em dashes removed, bold list headers turned
  into tables or plain lists, and "e2ee" replaced by what the store does
  (AES-256-GCM on this machine).
- `trady guide install` no longer reads `skills/trady/SKILL.md` from the
  current folder, which let a repo plant instructions for your AI agent.
  The installed skill comes from the binary.
- Caption text drops `{ } < > \`, so words in a recording cannot restyle
  or hide captions.
- `trady secret show --reveal` asks the person in a window of their own
  (macOS, or Linux with zenity). An AI agent in a pseudo-terminal can no
  longer pass as a person. Cancel gives `DECLINED`; no window gives
  `NEEDS_PERSON`.
- On macOS the store key reaches the keychain through `security -i` on
  stdin, not as a command line argument.
- Every command rejects unknown flags, flags without a value, and missing
  or extra arguments (`USAGE`, exit 2).

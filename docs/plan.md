# Roadmap

Where trady is going, what works today, and what comes next. The command
line in this repository is free and open source. The paid plan adds the
apps and the hosted service, which live in separate repositories.

## Goal

trady is a content studio on your own computer. It turns what you record
into content you can post: short captioned clips from a long recording
today, then motion graphics, and later scripts and audio. Speech is turned
into text on your machine, video is cut and rendered on your machine, and
the CLI uploads nothing. You and your AI agent use the same command.

| Value | What it means for trady |
|---|---|
| Open source, for transparency | The CLI is AGPL. How a moment is chosen is a rule you can read, not a hidden score. |
| Self-hosted, for ownership | Recordings, transcripts, models and results stay on your machine. |
| Private, for protection | The CLI makes no network calls and sends nothing to an AI service. The paid cloud is opt-in. |
| Secure, for trust | trady's records are encrypted with AES-256-GCM in `~/.trady`. |
| Cloud, for convenience | Planned: a paid plan that renders on a server when your machine is too slow and shares results for review. Optional. |
| Commercial, for sustainability | A commercial licence for the CLI, and later the paid plan, pay for the work. |

## Works today

As of v0.0.1, the release you can download. v1.0.0 renames these
commands; that command tree is built and waits for its release (see
below).

| Area | What you can do |
|---|---|
| Recordings | `source add`, `list`, `rm` keep a list of your recordings; ffprobe reads their length. The file itself is never changed. |
| Transcripts | `source transcribe` turns speech into text with whisper.cpp and a model on your machine; `source transcript` prints it. |
| Moments | `project create` ties a project to a recording; `project run` ranks moments of it by local rules (cue words, questions, numbers, speech pace). `moment list` shows them. Without a transcript it uses evenly spaced windows. |
| Clips | `project run` cuts each moment with ffmpeg and burns in captions, one line per spoken segment, from a saved transcript or, when whisper.cpp and a model are installed, a new one. `clip list` shows the results. |
| Secrets | `secret set`, `list`, `show`, `rm` keep keys in the encrypted store; an agent can set one from the environment but cannot print it. |
| Jobs | `job list` and `job get` show each run and what it made. |
| Health | `doctor` shows which local tools and models trady finds. |
| Agents | `TRADY_AGENT=1` and `-o json` for an agent; `guide` explains the commands; `guide install` writes the trady skill for Cursor. `schema` lists every command. |
| Install | One file for macOS, Linux and Windows (amd64 and arm64). `install.sh` installs only a download that matches the release checksums. |

## Comes next

The three v1.0.0 rows are built and wait for the release; the
[changelog](../CHANGELOG.md) lists every change.

| Step | What it adds |
|---|---|
| v1.0.0: one command structure | The same grammar as komando: `trady TYPE VERB NAME` for `source`, `transcript`, `moment` and `clip`, and `trady NOUN [KIND] VERB` for trady's own things. After `trady source add talk.mp4`, `trady clip create talk` goes from the recording to captioned clips. Long renders run in the background; `status` lists them and `--attach` follows one. No `project`, `job` or `secret` any more. |
| v1.0.0: better captions | Captions word by word, in a style, from the word times whisper.cpp gives. An agent can pick the moments itself (`moment add`). |
| v1.0.0: setup help | `engine` and `model` list the outside programs and models trady needs. `doctor` prints the next command for every missing one, and checks that ffmpeg can burn in captions. `model install` prints the command to download a missing model, and checks the model file against its checksum. |
| Motion graphics | `animation create` renders a short animation from a template on your machine, with ffmpeg: a title card, a quote whose words appear as they were spoken, a name bar for the bottom of a video, an audiogram for audio-only recordings, a list that appears point by point, a counter. Formats mp4, webm, mov, gif, or one png frame to check the look. |
| Clips ready to post | Your own caption styles, square and vertical clips with a centre crop, and a file with a title and hashtags for each clip. Posting clips to social networks is the job of [kongkow](https://github.com/sgnd/kongkow), a separate command line. |
| Agents over MCP | A local MCP server over the same commands. |
| Your own templates | Make and edit templates, and put an animation at the start or end of each clip. |
| Vertical video that follows the speaker | A 9:16 crop that tracks the face of the person speaking. |
| Shorter clips | Cut the silences out of a clip. |
| A full security audit | Of the whole CLI, after the new command structure. |

Later:

| Item | Note |
|---|---|
| Scripts | Planned; not designed yet. |
| Audio content | Planned; not designed yet. |
| Saved chains of commands, export and import | Run the same steps on every new recording; move your work to another machine. |
| A local language model to judge moments | Only if it ranks moments better than the rules do. |
| Signed checksums and notarized macOS binaries | So a download can be proven to come from us. |

## Paid plan

None of the paid plan is built yet. The CLI stays complete without an
account. The paid plan will add apps and a server, in the private
repositories `efolusi/trady-apps` (Mac, iPhone and iPad) and
`efolusi/trady-cloud` (the hosted service and the web app). Every app will
use the same core as the CLI.

| What you will get | Where |
|---|---|
| Edit on a timeline, pick moments while you watch, drag captions into place, and a queue of renders with previews | Mac, iPhone and iPad apps |
| Record the screen, the camera and sound | Mac, iPhone and iPad apps |
| Render long recordings on your own machine, without an upload | Mac app |
| A motion editor with keyframes, and templates designed while you watch the result | Mac, iPhone and iPad apps |
| Render on a server, for a machine that is too slow | Cloud |
| Review links to share a clip, and your work on all your devices | Cloud, web app |
| Sign in with your Efolusi account, the same one other Efolusi products use | Efolusi account and billing |

The web app comes after rendering on a server works. Login and billing come from the shared Efolusi account and
billing service and are never built into trady.

## How this file is kept

An item moves to "Works today" in the release that ships it. An item that
is put off stays here with the reason. The history of this file is in git.

# Roadmap

Where Trady is going, what works today, and what is coming soon. The command
line in this repository is free and open source. The paid plan adds the
apps and the hosted service, which live in separate repositories.

## Goal

Trady is a content studio on your own computer. It turns what you record
into content you can post: short captioned clips from a long recording
today. Motion graphics, scripts and audio are coming soon. Speech is turned
into text on your machine, video is cut and rendered on your machine, and
the CLI uploads nothing. You and your AI agent use the same command.

| Value | What it means for Trady |
|---|---|
| Open source, for transparency | The CLI is AGPL. How a moment is chosen is a rule you can read, not a hidden score. |
| Self-hosted, for ownership | Recordings, transcripts, models and results stay on your machine. |
| Private, for protection | The CLI has no network code and sends nothing to an AI service. A YouTube or TikTok link is fetched by the yt-dlp you installed, only after you turned links on. The paid cloud is opt-in. |
| Secure, for trust | Trady's records are encrypted with AES-256-GCM in `~/.trady`. |
| Cloud, for convenience | Coming soon: a paid plan that renders on a server when your machine is too slow and shares results for review. Optional. |
| Commercial, for sustainability | A commercial licence for the CLI pays for the work. The paid plan is coming soon. |

## Works today

What the [newest release](https://github.com/sgnd/trady/releases/latest) does. The
[changelog](../CHANGELOG.md) lists every change.

| Area | What you can do |
|---|---|
| Recordings | `source add`, `list`, `show`, `remove` keep a list of your recordings; ffprobe reads their length. The file itself is never changed. With links on (`config set links on`, a person at a terminal), `source add LINK` fetches one YouTube or TikTok video with the yt-dlp you installed. `source read` reads the info file, subtitles and live chat yt-dlp saved beside a recording. |
| Transcripts | `transcript create` turns speech into text with whisper.cpp and a model on your machine, with the time of each word; `transcript read` prints it. `--language` names the spoken language (auto by default). `transcript import` uses an `.srt` or `.vtt` file instead, and `transcript export` writes the whole transcript as one `.srt`. |
| Moments | `moment create` ranks moments by local rules (cue words in English and Indonesian, questions, numbers, speech pace); without a transcript it uses evenly spaced windows. `--signals` adds optional local signals (loudness, a chat file's spikes, scene changes) read with ffmpeg or from the file, without a model. `moment add` keeps a moment that you or your agent picked. `moment list` shows them, and `moment export` writes them as an `.edl` or `.csv` for a video editor. |
| Clips | After `trady source add talk.mp4`, `trady clip create talk` cuts each moment with ffmpeg and burns in captions word by word, in a style (`style list`): one of five built in, or your own style file (`style export`). It makes a missing transcript and missing moments first. `clip list` shows the results. `--frame crop` or `--frame blur` makes vertical 9:16 clips, `--heading on` draws the moment's title at the top, `--teaser on` plays its peak first, `--loudness on` brings the sound to one level, and a JSON file beside each clip describes it. |
| Long runs | `transcript create` and `clip create` run in the background; `status` lists the runs and `--attach` follows one. On Windows, CI tests the worker with a stand-in job; cuts and transcripts are tested on Linux. |
| Setup | `engine` and `model` list the programs and models Trady needs. `doctor` prints the next command for every missing one, and checks that ffmpeg can burn in captions. Trady itself downloads nothing: `model install` prints the download command, and checks the file you downloaded against its checksum. |
| Agents | `-o json` for an agent, with the exit codes of Komando and error codes named the way Komando names them; `schema` lists every command; `agent skill install` writes the Trady skill for Claude Code, Codex, Cursor, Gemini CLI, Cline, Kiro and Factory; `agent mcp start` serves the commands to an agent as a local MCP server. |
| Install | One file for macOS, Linux and Windows (amd64 and arm64). `install.sh`, `brew install sgnd/tap/trady` and `scoop install sgnd/trady` install only a download that matches the release checksums. |

## Coming soon

| Step | What it adds |
|---|---|
| Motion graphics | `animation create` renders a short animation from a template on your machine, with ffmpeg: a title card, a quote whose words appear as they were spoken, a name bar for the bottom of a video, an audiogram for audio-only recordings, a list that appears point by point, a counter. Formats mp4, webm, mov, gif, or one png frame to check the look. |
| Clips ready to post | Square clips, and a title and hashtags for each clip. Posting clips to social networks is the job of [Kongkow](https://github.com/sgnd/kongkow), a separate command line. |
| Your own templates | Make and edit animation templates, and put an animation at the start or end of each clip. |
| Vertical video that follows the speaker | A 9:16 crop that tracks the face of the person speaking. |
| Shorter clips | Cut the silences out of a clip. |

Also coming soon:

| Item | Note |
|---|---|
| Scripts and audio content | Made from your recordings. |
| Saved chains of commands, export and import | Run the same steps on every new recording; move your work to another machine. |
| A local language model to judge moments | Only if it ranks moments better than the rules do. |
| Signed checksums and notarized macOS binaries | So a download can be proven to come from us. |

## Paid plan

The paid plan is coming soon. The CLI stays complete without an
account. The paid plan will add apps and a server, in the private
repositories `efolusi/trady-apps` (the web app, and the Mac, iPhone and iPad apps) and
`efolusi/trady-cloud` (the hosted service). Every app will
use the same core as the CLI.

| What you will get | Where |
|---|---|
| Edit on a timeline, pick moments while you watch, drag captions into place, and a queue of renders with previews | Mac, iPhone and iPad apps |
| Record the screen, the camera and sound | Mac, iPhone and iPad apps |
| Render long recordings on your own machine, without an upload | Mac app |
| A motion editor with keyframes, and templates designed while you watch the result | Mac, iPhone and iPad apps |
| Render on a server, for a machine that is too slow | Cloud |
| Review links to share a clip, and your work on all your devices | Cloud, web app |
| Sign in with your Efolusi ID, the same one other Efolusi products use | Efolusi ID and billing |

The web app needs rendering on a server first. Sign-in comes from
Efolusi ID and billing from the shared Efolusi billing service; neither is
built into Trady.

## How this file is kept

An item moves to "Works today" in the release that ships it. The history of this file is in git.

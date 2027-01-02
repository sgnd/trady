# Clips

## Flow

```bash
trady source add ep1 ./long.mp4
trady clip create ep1 --to ./exports
trady clip list ep1
trady status
```

`clip create` runs the steps that are missing: it makes the transcript
when whisper.cpp and a model are installed and none is saved, and the
moments when the recording has none. Each step has its own command too:

```bash
trady transcript create ep1   # the timed text
trady moment create ep1       # score it and save the best moments
trady moment list ep1         # see them, with their IDs
trady moment remove ep1 3f2a9c1d   # drop one before cutting
trady clip create ep1         # cut the moments that are left
```

`trady source add NAME PATH` names one recording; `trady source add
PATH...` adds each file under the name of its file. With two words, the
first is a path when it is a file, or when it has a `/` or a recording's
file ending (`.mp4`, `.mov`, `.wav` and the like): such a word that is not
there stops with `FILE_NOT_FOUND`, and nothing is added. ffprobe reads
each file before any is added: a file it cannot read as video or audio,
or one with no sound and no picture (a text file), stops with
`FILE_UNSUPPORTED` (exit 2), and nothing is added. A file Trady may not
open stops with `FILE_NOT_FOUND` (exit 3), and an ffprobe that would not
start or crashed with `ENGINE_FAILED` (exit 1); nothing is added either
way. Only a regular file is opened: a named pipe, a device, or a process
substitution such as `<(...)` stops with `FILE_NOT_FOUND` (exit 3) and
"it is not a regular file", because reading one could wait with no end.
Save the stream to a file first. Without ffprobe the file is added with a note, and its length stays
unknown.

## Records (sealed)

| Record | What it holds |
|---|---|
| `source` | Path of a local media file, plus duration and size when ffprobe is installed |
| `transcript` | Timed text of a source, made locally or read from a subtitle file (see [captions.md](captions.md)) |
| `moment` | One window of a source, scored or picked |
| `clip` | The file of one moment, named before its cut starts, the `.srt` and `.json` Trady wrote beside it, and whether it was rendered or why its cut failed |
| `written` | One file an export command wrote: its path, size and SHA-256 |
| `run` | One `clip create` or `transcript create`: what its worker does and how it ended; `trady status` lists them by start, oldest first, and `--limit N` shows the N newest |

Moments, clips and runs hang on their source. `source remove` removes the
source and every record on it. Files on disk stay, with one exception: for
a recording fetched from a link, the folder Trady made for its video goes
too ([links.md](links.md#add-a-link)).

## Scope

With a transcript, `moment create` scores moments locally: it builds 15 to
60 second windows on sentence edges and ranks them by cue words, questions,
numbers and how lively the speech is. It needs no model and is a simple
ranking, not an AI judge. The edges of a scored moment sit in the
pauses of the recording: ffmpeg's `silencedetect` reads up to 1.5 s of
audio around each edge, and the moment starts up to a quarter of a second
before the speech of its first word and ends up to a quarter of a second
after the speech of its last word, so a clip neither opens inside its
first word nor ends on the next one. Where the audio shows no pause, the
moment starts a quarter of a second before its first word (never before
the start of the word before it) and ends a quarter of a second before
the next word, never before its own last word starts (a transcript
without word times: never before the end of the segment before, and at the
end of its own last one). Speech that runs on with only commas is split at a comma once a
part passes 15 seconds, and at its longest pause before 30 seconds, so a
window can start inside it. Without a transcript, or when no 15 to 60
second span of it ends on a sentence end, it falls back to evenly spaced
windows. Nothing analysed those, so they get no score (`score` 0, `-` in
`moment list`) and the category `none`. The `selection` field in the
result says which and why.
`--signals` adds loudness, chat, scene and topic changes to the score
([Signals](#signals)).

How many moments it looks for follows the length of the recording: one
for each full 2 minutes, at least 1 and at most 8. A recording of 5
minutes gets up to 2 moments, and one of 16 minutes or longer up to 8.
Each scored moment is 15 to 60 seconds long before its edges move into
the pauses, starts and ends on a sentence edge (from a subtitle file it can start at
any cue), and does not overlap another. There are fewer when the transcript has fewer such windows. The evenly spaced windows are 45
seconds long, one for each full 90 seconds, also at least 1 and at most 8;
a window shorter than 5 seconds is left out, so a recording shorter than
that gets no moment, and `moment create` says that it is too short.

The cue words follow the language of the transcript. Trady has its own
lists for English (`en`) and Indonesian (`id`): words of strong opinion
and contrast, question words, steps and numbers, the words a story starts
with, and superlatives. Indonesian words that plain talk uses all the
time (`tapi`, `terus`, `banget`, `sekali` and the like) are not cue
words. An Indonesian word also counts with the particle
`-nya`, `-lah`, `-kah` or `-pun` on it (`rahasianya` counts as
`rahasia`). A transcript in another language is scored by the rules that
need no words (questions, exclamations, numbers, speech pace), and
`selection` says it was scored without cue words. A transcript without a
language, made before Trady kept one, is scored in English as before.
A transcript imported from a subtitle file
([captions.md](captions.md#use-a-subtitle-file)) has no word times, so its
windows sit on the edges of its cues: a moment ends with its last cue, and
it can start in the middle of a sentence when a cue does. An edge moves only into a silence outside the
cues, since one inside a cue can be a pause between its words.
`moment create` replaces the scored moments of the last scoring. A
window it makes again (the same start and end) keeps its moment ID and
its clip records, so the clips Trady cut for it stay Trady's and
`clip create --overwrite` may replace them. A scored moment it does not
make again goes with its clip records; the clip files on disk stay, and
the result's `clip_records_dropped` counts those records. Picked moments
and their clips stay.

You can pick the moments yourself with `trady moment add NAME --start SEC
--end SEC [--title TEXT]`: each pick is 5 to 180 seconds long, picks may
not overlap, and a recording has at most 8. When there are picks,
`clip create` cuts exactly those. `trady moment remove NAME --picked`
removes them, and `--all` removes every moment. Their clip records go
with them; the clip files on disk stay. An AI agent that removes
more than 3 moments at once stops with `CONFIRM_REQUIRED` (exit 6); it adds
`--yes` after the person agreed. A pick is cut at exactly the times you
give: no lead-in is added.

`clip create` cuts the moments the recording has, and scores new ones
only when it has none, or when it made the transcript in the same run.
After `trady transcript create`, run `trady moment create NAME` to score
the new transcript. Each run replaces the clip records of the last one,
each as it starts to write over that clip's file; a run that was stopped
keeps the records of the files it did not reach.
Clips are cut with ffmpeg. `clip create` exits 0 only when every clip
exists. A `--to` folder that you may not write in, or that cannot be made
there, stops it with `WRITE_FAILED` (exit 1) before a run starts, and
`--dry-run` says so too (on Windows only the run checks it). Without ffmpeg it starts nothing and fails with `ENGINE_MISSING`
(exit 3); `trady engine install ffmpeg` shows how to install it. If ffmpeg
is there but a cut fails, it fails with `RENDER_FAILED` (exit 1), and so
does a recording shorter than 5 seconds, which has no moment to cut. With
whisper.cpp and a model, captions are burned in; `--style` and
`--captions` change how ([captions.md](captions.md)). `--frame` cuts
vertical 9:16 clips ([Vertical clips](#vertical-clips)). `--heading`
draws the moment's title at the top ([Heading](#heading)), and `--teaser`
plays the moment's peak before the clip ([Teaser](#teaser)),
`--cut-pauses` cuts the silences between words short ([Pauses](#pauses)), and `--loudness`
brings the clip's sound to one level ([Loudness](#loudness)). Beside each clip
goes a `.json` that says what it is: the recording, the times, the
moment, the frame, the captions and the words spoken
([output.md](output.md#clip-sidecar)); `--sidecar off` writes none.

Without `--to`, the clips go into `~/.trady/exports/<recording ID>/`. The
result names every file the run wrote by its full path, as text (`wrote
PATH`) and as JSON (`files`), also when it is read back with `--attach`.
A run that is stopped, or fails partway, names the files it finished, and
not the one it was cutting; one that was killed may miss its last clip. In text a line break in a path is shown as
`\n`, so each file stays on one line; JSON has the path as it is.

A clip never goes over a file that is there. With `--overwrite`, `clip
create` replaces a clip that a clip record says Trady made, and the `.srt`
and `.json` beside it when the record says Trady wrote them, also one that a
stopped run or a failed cut left; any other
file stops the run with `FILE_EXISTS` (exit 8) before a clip is cut. The
records are those of the last run: after a run into another `--to`, Trady
has no record of making the clips in the first folder, so it leaves them as
they are. `clip create --dry-run` lists the files it would write. When the recording has no transcript and whisper-cli or its model
is missing, the run makes no captions: the dry run then says `captions:
off` with the reason and lists no `.srt`. A moment with no speech gets no
`.srt`, and the dry run lists none for it. When the run makes the
transcript first, speech is not known before it, so the dry run lists each
`.srt` the run may write.

ffmpeg cuts each clip into a new folder of Trady's own beside it
(`.trady-cut-*`), and Trady then moves the clip, its `.srt` and its `.json`
into place. With `--sidecar off` and `--overwrite`, a `.json` Trady wrote
beside a clip it cuts again goes, since it says what the old cut was.
Trady never writes through a link: a link at the clip's or the `.srt`'s
name makes the clip fail with a note that says so, and the link stays as it
was. A regular file that comes to either name during the run stays as it
is and the clip fails, except with `--overwrite` where the run replaces a
clip Trady made: there that file is replaced. The `.json` follows the same
rules, but its clip stays cut: a link at its name, or a regular file that
comes to it during the run, stays as it is, and the clip gets a note that
its `.json` was not written. With `--overwrite`, where the run replaces a
`.json` Trady made, a regular file there is replaced.

The `.trady-cut-*` folder is removed after the cut, also after a failed
cut or a `--stop`. A hard stop (the process killed, a power cut) can leave
one, with a partial clip in it. Trady does not remove such a folder later,
since another run into the same folder may be using it: remove it by hand
when no `clip create` runs there.

`clip list` shows one line for each clip: its path, or a short note that says
why it was not cut. Of what ffmpeg printed that is the last line that may name
the cause: progress, statistics of the encoders and closing lines such as
`Conversion failed!` are passed over. When no such line is left, or a signal ended ffmpeg, the note says how
ffmpeg ended. `-o json` has the whole note, and the list says so when it
shortened one. The clip that a `--stop` ended says that the run was stopped.

## Signals

`moment create` scores by the words of the transcript unless you ask for
more. `--signals` names what scores the moments, joined by commas:

```bash
trady moment create ep1 --signals words,loudness,scene
trady moment create ep1 --chat ./ep1.live_chat.json   # words and chat
trady moment create ep1 --signals loudness            # not the words
trady moment create ep1 --signals words,topic         # edges where the topic changes
```

Your existing moments and clips do not change. Without `--signals` and
`--chat`, `moment create` scores as before, with the same moments and
scores. A recording's saved moments keep their scores until `moment create`
runs on it again; only that run uses the signals you name. Picked moments
are never scored. `clip create` scores by the words, as before.

Each signal is local and optional: no model, no network.

| Signal | What it reads | How a second counts (0 to 1) | Points at 1 |
|---|---|---|---|
| `words` | The transcript: cue words, questions, numbers, speech pace | Not a part: its points are the word score over the 40 of an empty window | Its own |
| `loudness` | One ffmpeg run with the `ebur128` filter: the loudest momentary loudness of each second | 0 up to 3 LU over the recording's usual loudness (the median of its seconds above -70 LUFS), 1 from 12 LU over it: laughter, shouting, applause | 15 |
| `chat` | The chat file of `--chat`, counted per second | The messages of the 10 seconds around it (5 before, 4 after) over their median for the recording; 1 from a rise of twice the median (at least 5 messages) | 20 |
| `scene` | One ffmpeg run with the `scdet` filter, which scores every frame: the highest scene score of each second | 0 up to a score of 10, 1 from 40: a cut, a new scene | 10 |
| `topic` | The transcript: where its words change ([Topic changes](#topic-changes)) | Not by the second: half for a clear change at the window's start and half for one at its end | 30 |

A window's part of loudness, chat and scene is its highest second, and its
score is the word score (40 without `words`) plus the points of each
signal: 15 x loudness + 20 x chat + 10 x scene + 30 x topic. The best windows that do not overlap
become the moments, as without signals. Each moment's `signals` field
names what scored it: `words` with its points, and each other signal with
its `part` and its `points`. The result's `signals` lists the signals
that scored the moments.

Without a transcript, or when no window of it ends on a sentence end, the
moments sit on the peaks of the signals instead of evenly spaced windows:
30 seconds from 20 seconds before a peak (what is reacted to comes before
the reaction), the strongest peaks first. Their category is the signal
that adds the most points, and their title says the time (`Moment at
3:20`).

A signal that cannot be read is left out with a note in `signal_notes`,
not a failure: ffmpeg is missing, the recording has no sound or no
picture, the sound is silent, ffmpeg gives no reading at all, or the chat
file has no message within the recording. A signal is never a row of
zeros that nothing was read for. When `words` was left out and no signal could be read, the
words score after all.

The chat file is one you already have beside the recording. Trady reads
two forms:

- yt-dlp's `live_chat.json` (JSON Lines): each chat item a line adds is
  one message, at its `videoOffsetTimeMsec`, which a chat replay has in
  the action and a chat yt-dlp saved while the stream was live has beside
  it on the line;
- a text file with one message a line, its time first, then a tab or a
  space: seconds (`12.5`) or `[H:]MM:SS` (`1:02:03`), maybe in brackets
  (`[0:01:23] name: text`). Blank lines and lines that start with `#` are
  skipped.

Only the times are read: no name and no text is kept. A broken line, a
time before the recording or past 48 hours, and a line over 1 MiB are
skipped, and `signal_notes` counts them. A file over 1 GiB, or one in
which no line is in either form, stops with `CHAT_INVALID` (exit 2); a
path that is not a file stops with `FILE_NOT_FOUND` (exit 3). The chat
signal without `--chat` is a `USAGE` error.

Each of loudness and scene is one more ffmpeg run over the recording. On
a generated 10-minute recording (640x360, 25 frames a second) on an Apple
silicon Mac, loudness took about 0.5 s and scene about 1.5 s; scene
decodes every frame, so it grows with the size of the picture.

### Topic changes

`--signals words,topic` prefers moments that start and end where the talk
moves to another topic, so a clip is less often the end of one story and
the start of the next. It finds the changes by word overlap, without a
model: at each edge between two segments of the transcript, it compares
the words of the 45 seconds before with those of the 45 seconds after.
Where they have clearly less in common than around the edges near by, the
topic changes; two changes are at least 15 seconds apart. Words that any
topic uses (`the`, `because`, `yang`, `karena`) do not count, in English
and Indonesian together, since people mix them; an Indonesian ending
(`-nya`, `-lah`, `-kah`, `-pun`) and an English `'s` or plural `s` are cut
off first, so `rotinya` is `roti`. In another language every word counts,
which finds fewer changes. The start and the end of the recording are no
change.

It is a preference, not a rule: a window with a much better word score
still wins, and a moment is still 15 to 60 seconds long, so a longer topic
gets a change at one edge at most. Then the edges move into the pauses as
always. Without a transcript, or in one that keeps to one topic, the
signal is left out with a note. It needs no word times, so it works for an
imported subtitle file too.

## Edit list

```bash
trady moment export ep1 --to ./ep1.edl
trady moment export ep1 --to ./ep1.csv
```

`moment export` writes the moments `clip create` would cut (the picks when
there are any, else the scored ones), in the order of the recording, to
one file, so you can finish the cut in a video editor. Nothing is cut. The
file's ending says the form:

| Ending | What it is |
|---|---|
| `.edl` | A CMX 3600 edit list: one cut of picture and sound per moment, one after the other, with the recording's file name and the moment's title as comments. It needs ffprobe, for the frame rate |
| `.csv` | A table: `moment` (the ID), `title`, `category`, `score`, `picked`, `start_sec`, `end_sec`, `duration_sec`, `start`, `end` (`H:MM:SS.mmm`) and `file`. It needs no program |

An `.edl` counts in frames, so its times are rounded to the nearest one.
Set the editor's timeline to the `frame_rate` in the result. The timecode is
non-drop, and the recording's own clock is taken to start at
`00:00:00:00`: with a camera file whose timecode starts elsewhere, or a
recording with a changing frame rate, check the first cut, or use the
`.csv`. A recording without a picture, one of 100 frames a second or
more, and a moment that ends past 24 hours have no `.edl` (`USAGE`, exit
2). In the `.csv`, a text that starts with `=`, `+`, `-` or `@`, or has one
right after a `;`, gets a `'` before it, so a spreadsheet shows it and
does not run it.

A file that is there is replaced only with `--overwrite`, and only when
it is still as Trady wrote it, as with
[`transcript export`](captions.md#subtitles-of-the-whole-recording).

## Vertical clips

`clip create --frame MODE` says which picture each clip gets:

| Mode | Clip |
|---|---|
| `original` (default) | The recording's own size and shape |
| `crop` | Vertical 9:16, 1080x1920: the picture fills the frame, and what sticks out on the sides is cut off evenly |
| `blur` | Vertical 9:16, 1080x1920: the whole picture in the middle, over a blurred copy of itself that fills the frame |

```bash
trady clip create ep1 --frame crop
trady clip create ep1 --frame blur --dry-run   # shows the ffmpeg filter
```

Both vertical modes are one ffmpeg filter and need no model: `crop` keeps
the middle of the picture, so a speaker at the edge can fall outside it;
`blur` keeps everything. Both first make the pixels square
(`scale=iw*sar:ih`), so a recording stored with wide pixels, such as
1440x1080 shown as 16:9, keeps its shape. These are the filters
`--dry-run` shows:

| Mode | ffmpeg `-vf` |
|---|---|
| `crop` | `scale=iw*sar:ih,setsar=1,scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920,setsar=1` |
| `blur` | `scale=iw*sar:ih,setsar=1,split[back][front];[back]scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920,boxblur=20:2[blurred];[front]scale=1080:1920:force_original_aspect_ratio=decrease[sharp];[blurred][sharp]overlay=(W-w)/2:(H-h)/2,setsar=1` |

Captions are drawn on the vertical picture, after the frame is made. In a
vertical clip they stand a quarter of the height above the bottom, clear
of the buttons a phone app lays over the lower part
([captions.md](captions.md#how-the-captions-look)).

A recording that ffprobe read and found no picture in (audio only) has no
vertical frame: `--frame crop` or `blur` stops with `FRAME_UNSUPPORTED`
(exit 2) before a run starts. The result of a run, and of `--dry-run`,
names the frame and the size of the clips (`frame`, `width`, `height`).

## Heading

`clip create --heading on` draws a heading at the top of each clip: the
moment's title, for the first 3 seconds of the moment (the style's `for_sec`). `--heading-text TEXT` gives the
text of every clip instead (plain text, at most 120 characters), and
`--heading-for SEC` how long it stands from where the moment starts, 1 to
60 seconds or `all` for the whole moment (after a teaser, when the clip
has one). Either of them turns the heading on; with `--heading off`
they are a usage error. The heading is off by default.

```bash
trady clip create ep1 --heading on --frame crop
trady clip create ep1 --heading-text "Watch this" --heading-for all
```

| Part | How it looks |
|---|---|
| Text | The heading look of the caption style: its font, size, weight and text colour, in a box of its box colour ([style files](captions.md#style-files)); long text wraps onto more lines |
| Place | The top centre: 6% of the height below the top in the recording's frame, 12% in a vertical frame, clear of the bar a phone app lays over the top |
| Time | From where the moment starts for `--heading-for` seconds (without it, the style's `for_sec`: 3 s in `highlight`), fading in and out over the style's `fade_ms` (0.2 s in `highlight`); never past the clip's end. With a teaser, the heading comes when the moment starts, after the teaser: the teaser shows none |

The heading is burned in with libass, in the same ffmpeg run as the cut,
after the frame and the captions. A scored moment's title is its first
sentence. A moment without a title of its own gets no heading from
`--heading on`: one picked with `moment add` without `--title` (titled
`Picked moment`), and the even windows Trady falls back to (`Moment 1`
and on). Its clip is cut without a heading, `clip list` notes why, and
the result's `heading_note` counts those clips; give the moment a
`--title`, or use `--heading-text`, which every clip gets. Markup in a
title cannot restyle the heading: style blocks such as `{\an8}` and
braces are dropped; `<`, `>` and a backslash stay as plain characters
(a backslash gets an invisible word joiner after it, so `\N` stays text). When this ffmpeg has no libass, or a title has no text left
once markup is dropped, the clip is cut without a heading, and
`clip list` notes why; `heading_note` also counts the clips cut without
libass. A
recording that ffprobe read and found no picture in has nothing to draw
on: `--heading` stops with `HEADING_UNSUPPORTED` (exit 2) before a run
starts.

## Teaser

`clip create --teaser on` plays the moment's strongest 2 to 3 seconds of
speech before each clip, then the whole moment. It is off by default.

Trady chooses the teaser from the transcript's word times, by the same
rules it scores moments with: cue words, a question or an exclamation, a
number, lively speech. A teaser starts 0.2 s before a word (never before
the moment) and ends at the end of a later word, and uses only words
wholly inside the moment. A teaser in the moment's first 3 seconds is
taken only when no later one fits, since the clip plays those seconds
right after it; between two teasers that score the same, the earlier one
wins. A moment without 2 to 3 seconds of speech with word times (no
transcript, one imported from a subtitle file or made by v0.0.1, silence) is cut without a
teaser: `clip list` notes why, and the result's `teaser_note` counts those
clips.

The teaser and the moment are cut in one ffmpeg run: the recording is
read twice, once for each span, and the spans are joined with `concat`
before the frame, the captions and the heading are drawn, so the clip is
one picture and one sound. `--dry-run` shows the graph (`graph`):

```text
[0:v][0:a][1:v][1:a]concat=n=2:v=1:a=1[c][a];[c]<the frame's filter>[v]
```

A recording whose picture comes late, or has a frame only every few
seconds, can have its sound stored before the place ffmpeg seeks to. Trady
looks where the sound of each span begins before it cuts. When the seek
would skip sound, the sound is read once more from the start of the
recording, without a seek, and the clip keeps it. The picture is read as
always, and `--dry-run` shows the graph without this.

A recording without a picture is joined as sound only
(`[0:a][1:a]concat=n=2:v=0:a=1[a]`). The sidecar names the teaser's span
in the recording; the moment starts that many seconds into the clip.

## Pauses

`clip create --cut-pauses on` cuts each pause inside a clip short: a
silence of 0.7 seconds or more between words becomes 0.3 seconds, half
before the cut and half after it. It is off by default, so clips cut
without it play as before.

```bash
trady clip create ep1 --cut-pauses on --dry-run   # how many pauses, how many seconds
trady clip create ep1 --cut-pauses on
```

ffmpeg's `silencedetect` finds the silences in the sound (below -35 dB),
since whisper.cpp's word times alone do not show them: a word often ends
where the next one starts. The word times say which silence is a pause. One
that holds a whole word is soft speech and stays. Laughter, applause or
music between words is no silence, so it stays too. A silence at the start
or the end of the moment stays, since a pick is cut at exactly the times
you give. Of more than 150 pauses in one moment, the longest 150 are
cut, and `pauses_note` says how many stay.

A clip with a pause cut out has a steady frame rate, the recording's own
and at least 25 frames a second, so a slide that changes inside a pause is
not lost.

Everything in the clip runs on the clock without the pauses: the picture
and the sound are cut at the same places in one ffmpeg run, the captions
(burned in or in the `.srt`) come with their words, the heading goes when
its time or the clip is over, and `--loudness` works on what is left. The
teaser is chosen without the pauses, so it plays 2 to 3 seconds also when
it runs over one. The moment itself does not change: `moment list` and
`moment export` show it whole, and the sidecar's `pauses` lists what is
not in the clip.

A moment without word times keeps its pauses: Trady could not tell soft
speech from silence there. That is so without a transcript, and with one
imported from a subtitle file or made by v0.0.1. A clip whose sound ffmpeg
could not read keeps them too. Those clips are cut all the same, `clip list`
notes why, and `pauses_note` in the result counts those clips.

After the cut Trady measures the clip with ffprobe. When the sound or the
picture is still as long as with the pauses, it would not fit its
captions, so that clip fails (`RENDER_FAILED`, exit 1) and says so. Without
ffprobe the clip stays, with a note that it was not checked.

## Loudness

`clip create --loudness on` brings the sound of each clip to one level
with ffmpeg's one-pass `loudnorm=I=-14:TP=-1.5:LRA=11,aresample=48000`: -14 LUFS, a true
peak of at most -1.5 dB, a common level for short clips in social feeds.
It is off by default, so clips cut without it sound as before.

A clip of one span gets it as `-af`. A clip with a teaser gets it on the
joined sound, inside the graph that `--dry-run` shows:

```text
[0:v][0:a][1:v][1:a]concat=n=2:v=1:a=1[c][a0];[a0]loudnorm=I=-14:TP=-1.5:LRA=11,aresample=48000[a];[c]<the frame's filter>[v]
```

The sidecar's `loudness` names the filter.

## Long runs

Transcribing and cutting take minutes, longer than an AI agent's tool call
waits. So `transcript create` and `clip create` start a run: a worker
process, Trady itself, that keeps going when the command ends.

```bash
trady clip create ep1 --wait 0          # start it and return at once
trady status                            # every run, going or ended
trady clip create ep1 --attach ID       # read its log on and wait for its end
trady clip create ep1 --attach ID --stop     # stop it, and ffmpeg with it
trady clip create ep1 --attach ID --remove   # remove an ended run's log and record
```

- The command follows the run's log for `--wait` (1 minute when not
  given). A run that ends in time gives its result and its exit code. A
  run still going ends the command with exit 7, `RUN_WAIT_TIMEOUT`: the
  result holds the run ID first, the log up to now and `next_from`, and the
  hint names `--attach ID --offset N`, which reads on from there.
- A run ID is 52 letters (256 random bits). The run's log is in
  `~/.trady/runs/<ID>/` (folder 0700, file 0600). A log read to its end
  goes; a run that ended more than 7 days ago goes when the next run
  starts; a running run never goes. `status` keeps the record of an ended
  run until then.
- One transcription or cut works at a time. The next run waits, and
  `status` shows it `queued`.
- `--stop` takes the worker's process ID from the run's record in the
  store, never from the log folder, and only while the worker holds its
  run, so another process never gets the signal. On macOS and Linux it
  asks the worker and its ffmpeg or whisper-cli to end, then ends them
  after 10 seconds.
- `--stop` answers with `status` `stopped` and, when the run recorded one
  before it ended, its `result` with the `files` it finished (the list is
  empty when it finished none); `--attach` then
  gives the same result with `RUN_STOPPED` (exit 1). A run that is not
  running gets `RUN_PROCESS_MISSING` (exit 3), and one that does not end
  `RUN_STOP_FAILED` (exit 1). When the run was stopped but the store did not
  take that, the answer has the store's own code, such as `STORE_BUSY`
  (exit 8), or `WRITE_FAILED` (exit 1), and the hint says what to do and
  how to read how far the run got.
- A run whose worker ended without saying how shows as `lost`; `--attach`
  then answers `RUN_PROCESS_MISSING` with the last line of the run's log.
  When the worker did its work but could not write the result to the store,
  that line says why, and the lines `wrote PATH` before it name the files.
  The `result` of a lost run holds the clips it recorded before it ended.
- While a run of a recording goes, `source remove`, `transcript import`,
  `transcript remove`, `moment remove`, `moment create` and `moment add` stop with
  `SOURCE_BUSY` (exit 8): the run's worker reads and writes those records.

On Windows the worker starts detached from the console, and a job object
ends ffmpeg and whisper-cli with a stopped worker. CI tests the worker
there (start, `--attach`, `--stop`, `--remove`, one run at a time) with a
stand-in job; the cut with ffmpeg and the transcript with whisper-cli are
tested on Linux only. `trady schema` says so on both commands.

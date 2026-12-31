package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/link"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// The most `source read` shows of what an info file and a folder hold.
const (
	maxSavedText      = 300 // characters of a title or a name
	maxSavedChapters  = 200
	maxSavedReplayed  = 5
	maxSavedSubtitles = 100
	maxSavedSec       = 48 * 60 * 60
)

// sourceRead reads the files yt-dlp saved beside a recording, under its
// name: the info file, the subtitles and the live chat. It changes
// nothing: it says what each holds and gives the command that uses it.
func sourceRead(c call) int {
	src, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	dir, base := filepath.Split(src.Path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return c.fail(errc(codeFileNotFound, "Trady cannot read the folder of the recording, %s", pathLine(dir)).
			WithHint("put the recording back where it was, or add it again from where it is now"))
	}
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	exports, err := inventory.ListWritten(c.ctx)
	if err != nil {
		return c.fail(storeErr(err))
	}
	_, err = inventory.GetTranscript(c.ctx, src.ID)
	if err != nil && !isNotFound(err) {
		return c.fail(storeErr(err))
	}
	d := sourceReadData{HasTranscript: err == nil, Source: src.Name, Folder: filepath.Clean(dir), Subtitles: []savedSubtitles{}}
	for _, e := range entries {
		rest, ours := strings.CutPrefix(e.Name(), stem+".")
		if !ours || !e.Type().IsRegular() || e.Name() == base {
			continue
		}
		file := filepath.Join(dir, e.Name())
		if slices.ContainsFunc(exports, func(w inventory.Written) bool { return w.Path == file && unchanged(w) }) {
			continue // Trady's own export, still as it wrote it
		}
		switch ext := strings.ToLower(filepath.Ext(e.Name())); {
		case rest == "info.json":
			d.readInfo(file)
		case rest == "live_chat.json":
			d.readChat(src, file)
		case ext == ".srt" || ext == ".vtt":
			d.readSubtitles(src, file, strings.TrimPrefix(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())), stem))
		}
	}
	out.P.Print(d)
	return 0
}

type sourceReadData struct {
	Source        string           `json:"source"`
	Folder        string           `json:"folder"`
	HasTranscript bool             `json:"has_transcript"` // an import would take its place
	Info          *savedInfo       `json:"info,omitempty"`
	Subtitles     []savedSubtitles `json:"subtitles"`
	Chat          *savedChat       `json:"chat,omitempty"`
	Notes         []string         `json:"notes,omitempty"` // a file that could not be used, and why
	subtitlesRead int
}

// savedInfo is what the info file says of the video. Its text comes from
// a website.
type savedInfo struct {
	File         string          `json:"file"`
	Title        string          `json:"title,omitempty"`
	Uploader     string          `json:"uploader,omitempty"`
	UploadDate   string          `json:"upload_date,omitempty"`
	Language     string          `json:"language,omitempty"`
	Chapters     []savedChapter  `json:"chapters"`
	MostReplayed []savedReplayed `json:"most_replayed"` // the strongest first
}

type savedChapter struct {
	StartSec float64 `json:"start_sec"`
	EndSec   float64 `json:"end_sec"`
	Title    string  `json:"title"`
}

type savedReplayed struct {
	StartSec float64 `json:"start_sec"`
	EndSec   float64 `json:"end_sec"`
	Value    float64 `json:"value"` // 0 to 1, against the most replayed part of the video
}

type savedSubtitles struct {
	File     string `json:"file"`
	Language string `json:"language,omitempty"` // as the file's name says it
	Format   string `json:"format"`
	CueCount int    `json:"cue_count"`
	Next     string `json:"next"`
}

type savedChat struct {
	File     string `json:"file"`
	Messages int    `json:"messages"` // counted; no name and no text is read
	Next     string `json:"next"`
}

func (d *sourceReadData) skip(file, why string) {
	d.Notes = append(d.Notes, filepath.Base(file)+" not used: "+why)
}

func (d *sourceReadData) readInfo(file string) {
	f, err := media.OpenRegular(file)
	if err != nil {
		d.skip(file, openWhy(err))
		return
	}
	defer f.Close()
	info, err := link.ReadInfo(f)
	if err != nil {
		d.skip(file, "it is no info file of yt-dlp that Trady can read")
		return
	}
	v := &savedInfo{File: file, Title: savedText(info.Title), Uploader: savedText(info.Uploader), UploadDate: savedText(info.UploadDate),
		Language: savedText(info.Language), Chapters: []savedChapter{}, MostReplayed: []savedReplayed{}}
	for _, ch := range info.Chapters {
		if savedSpan(ch.StartTime, ch.EndTime) && len(v.Chapters) < maxSavedChapters {
			v.Chapters = append(v.Chapters, savedChapter{ch.StartTime, ch.EndTime, savedText(ch.Title)})
		}
	}
	for _, h := range info.Heatmap {
		if savedSpan(h.StartTime, h.EndTime) && h.Value > 0 && h.Value <= 1 {
			v.MostReplayed = append(v.MostReplayed, savedReplayed{h.StartTime, h.EndTime, h.Value})
		}
	}
	slices.SortStableFunc(v.MostReplayed, func(a, b savedReplayed) int { return cmp.Compare(b.Value, a.Value) })
	v.MostReplayed = v.MostReplayed[:min(len(v.MostReplayed), maxSavedReplayed)]
	d.Info = v
}

// savedSpan says whether an info file's times are a span of a recording.
func savedSpan(start, end float64) bool { return start >= 0 && end > start && end <= maxSavedSec }

// savedText is a text of an info file on one line, cut to maxSavedText.
func savedText(s string) string {
	s = media.OneLine(s)
	if r := []rune(s); len(r) > maxSavedText {
		return string(r[:maxSavedText]) + "…"
	}
	return s
}

func (d *sourceReadData) readChat(src inventory.Source, file string) {
	counts, err := media.ReadChat(file)
	switch {
	case errors.Is(err, media.ErrChatTooLarge) || errors.Is(err, media.ErrChatUnknown) || errors.Is(err, media.ErrChatNotFile):
		d.skip(file, err.Error())
	case err != nil:
		d.skip(file, openWhy(err))
	case counts.Messages == 0:
		d.skip(file, "it holds no message")
	default:
		d.Chat = &savedChat{File: file, Messages: counts.Messages,
			Next: "trady moment create " + shellQuote(src.Name) + " --chat " + fileQuote(file)}
	}
}

var languageTag = regexp.MustCompile(`^[A-Za-z0-9-]{1,35}$`)

// readSubtitles reads a subtitle file; tag is what its name has between the
// recording's and the ending: a point and a language, or nothing. A tag with a point in it is the name of another recording.
func (d *sourceReadData) readSubtitles(src inventory.Source, file, tag string) {
	tag = strings.TrimPrefix(tag, ".")
	if strings.Contains(tag, ".") {
		return
	}
	if !languageTag.MatchString(tag) {
		tag = ""
	}
	if d.subtitlesRead++; d.subtitlesRead > maxSavedSubtitles {
		if d.subtitlesRead == maxSavedSubtitles+1 {
			d.Notes = append(d.Notes, fmt.Sprintf("there are more than %d subtitle files; the others were not read", maxSavedSubtitles))
		}
		return
	}
	subs, err := media.ReadSubtitles(file, src.DurationSec)
	if err != nil {
		d.skip(file, openWhy(err))
		return
	}
	next := "trady transcript import " + shellQuote(src.Name) + " --from " + fileQuote(file)
	lang, _, _ := strings.Cut(strings.ToLower(tag), "-") // en-US and id-orig are en and id
	if lang != media.AutoLanguage && media.ValidLanguage(lang) {
		next += " --language " + lang
	}
	d.Subtitles = append(d.Subtitles, savedSubtitles{File: file, Language: tag, Format: subs.Format, CueCount: len(subs.Segments), Next: next})
}

// openWhy is err without the path, which the note names.
func openWhy(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return err.Error()
}

func (d sourceReadData) Text() string {
	var b strings.Builder
	if d.Info == nil && len(d.Subtitles) == 0 && d.Chat == nil {
		fmt.Fprintf(&b, "no info file, subtitles or live chat that Trady can use is beside %s, in %s", out.SafeText(d.Source), pathLine(d.Folder))
	} else {
		fmt.Fprintf(&b, "beside %s, in %s", out.SafeText(d.Source), pathLine(d.Folder))
	}
	if i := d.Info; i != nil {
		fmt.Fprintf(&b, "\ninfo: %s", pathLine(i.File))
		for _, l := range [][2]string{{"title", i.Title}, {"uploader", i.Uploader}, {"uploaded", i.UploadDate}, {"language", i.Language}} {
			if l[1] != "" {
				fmt.Fprintf(&b, "\n  %s: %s", l[0], out.SafeText(l[1]))
			}
		}
		for _, ch := range i.Chapters {
			fmt.Fprintf(&b, "\n  chapter %.1f to %.1f s: %s", ch.StartSec, ch.EndSec, out.SafeText(ch.Title))
		}
		for _, r := range i.MostReplayed {
			fmt.Fprintf(&b, "\n  most replayed %.1f to %.1f s: %.2f", r.StartSec, r.EndSec, r.Value)
		}
	}
	for _, s := range d.Subtitles {
		lang := ""
		if s.Language != "" {
			lang = s.Language + ", "
		}
		fmt.Fprintf(&b, "\nsubtitles: %s (%s%s, %s)\n  use them: %s", pathLine(s.File), lang, s.Format, plural(s.CueCount, "cue"), s.Next)
	}
	if d.HasTranscript && len(d.Subtitles) > 0 {
		b.WriteString("\nthe recording has a transcript: an import takes its place")
	}
	if d.Chat != nil {
		fmt.Fprintf(&b, "\nchat: %s (%s)\n  use it: %s", pathLine(d.Chat.File), plural(d.Chat.Messages, "message"), d.Chat.Next)
	}
	for _, n := range d.Notes {
		b.WriteString("\nnote: " + pathLine(n))
	}
	return b.String()
}

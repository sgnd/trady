package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

const maxPickTitle = 120

// titleProblem says what is wrong with a title given on the command line
// (`moment add --title`, `clip create --heading-text`), or "": it is at
// most maxPickTitle characters of plain text.
func titleProblem(title string) string {
	if len([]rune(title)) > maxPickTitle {
		return fmt.Sprintf("is at most %d characters", maxPickTitle)
	}
	if strings.ContainsFunc(title, unicode.IsControl) {
		return "is plain text, without control characters or line breaks"
	}
	return ""
}

// scoreMoments replaces the scored moments of src with new ones: the best
// windows of the transcript in the language lang, scored with sig, else
// windows on the peaks of sig, else evenly spaced windows. A window made
// again keeps its ID and its clip records; the clip records of a window
// that goes go with it, and the files stay (inventory.ReplaceScored). The
// picked moments and their clips stay. The note says which way they were
// made; dropped is how many clip records went.
func scoreMoments(ctx context.Context, src inventory.Source, segs []inventory.Segment, lang string, sig media.Signals) (moments []inventory.Moment, note string, dropped int, err error) {
	made, note := scored(ctx, src, segs, lang, sig)
	moments, dropped, err = inventory.ReplaceScored(ctx, src.ID, made)
	if err != nil {
		return nil, "", 0, err
	}
	if moments == nil {
		moments = []inventory.Moment{}
	}
	return moments, note, dropped, nil
}

// scored are the moments a scoring of src would save, and how it made
// them: the best windows of the transcript in the language lang, scored
// with sig, with their edges in the silences of the recording; else
// windows on the peaks of sig's local signals; else evenly spaced windows.
func scored(ctx context.Context, src inventory.Source, segs []inventory.Segment, lang string, sig media.Signals) ([]inventory.Moment, string) {
	why := "no transcript, or no speech in it"
	if len(segs) > 0 {
		made := media.ScoreMoments(src.ID, segs, lang, media.MomentCount(src.DurationSec), quietIn(ctx, src), sig)
		if len(made) > 0 {
			return made, wordsNote(lang, sig)
		}
		why = "no 15 to 60 s span of the transcript ends on a sentence end"
	}
	if peaks := media.PeakMoments(src.ID, sig, src.DurationSec, media.MomentCount(src.DurationSec)); len(peaks) > 0 {
		return peaks, "found on the peaks of " + andList(sig.Local()) + " (" + why + ")"
	}
	if local := sig.Local(); len(local) > 0 {
		why += "; no peak in " + andList(local)
	}
	even := media.SuggestMoments(src.ID, src.DurationSec)
	if len(even) == 0 {
		return even, "the recording is shorter than 5 seconds, too short for a moment"
	}
	return even, "evenly spaced windows, not analysed, so no score (" + why + ")"
}

// wordsNote says how the windows of a transcript in the language lang were
// scored with sig.
func wordsNote(lang string, sig media.Signals) string {
	local := sig.Beside()
	if sig.NoWords {
		return "scored from the transcript's windows by " + andList(local) + ", not by its words"
	}
	also := ""
	if len(local) > 0 {
		also = "; also by " + andList(local)
	}
	switch {
	case !media.HasCueWords(lang):
		return "scored from the transcript without cue words: " + cueWordsFor(lang) + also
	case lang == "" || lang == media.AutoLanguage || lang == "en":
		return "scored from the transcript" + also
	}
	return "scored from the transcript, with the cue words for " + lang + also
}

// andList joins the signals as "a", "a and b" or "a, b and c".
func andList(sigs []media.Signal) string {
	words := make([]string, len(sigs))
	for i, s := range sigs {
		words[i] = string(s)
	}
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// momentSignals reads --signals and --chat of `moment create`: the signals
// to score with, in the order of media.AllSignals, and the chat file's
// path ("" for none). --chat turns the chat signal on; the chat signal
// without --chat is a usage error.
func momentSignals(c call) ([]media.Signal, string, error) {
	list := c.vals["--signals"]
	if list == "" {
		list = string(media.SignalWords)
	}
	named, err := media.ParseSignals(list)
	if err != nil {
		return nil, "", c.usage("moment create: --signals %v", err)
	}
	chat := c.vals["--chat"]
	if chat != "" && !slices.Contains(named, media.SignalChat) {
		named, _ = media.ParseSignals(list + "," + string(media.SignalChat))
	}
	if chat == "" && slices.Contains(named, media.SignalChat) {
		return nil, "", c.usage("moment create: the chat signal counts the messages of a chat file: give --chat FILE")
	}
	return named, chat, nil
}

// readChat counts the messages of the chat file at path for the chat
// signal. A path that is not a readable file is FILE_NOT_FOUND; a file
// too large or in no form Trady reads is CHAT_INVALID.
func readChat(path string) (media.ChatCounts, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return media.ChatCounts{}, errc(codeFileNotFound, "%v", pathLine(err.Error()))
	}
	counts, err := media.ReadChat(abs)
	switch {
	case err == nil:
		return counts, nil
	case errors.Is(err, fs.ErrNotExist):
		return counts, errc(codeFileNotFound, "no file at %s", pathLine(abs)).WithHint("give the path of the chat file, such as yt-dlp's .live_chat.json")
	case errors.Is(err, media.ErrChatNotFile):
		return counts, errc(codeFileNotFound, "%s is not a file", pathLine(abs)).WithHint("give the path of the chat file, such as yt-dlp's .live_chat.json")
	case errors.Is(err, media.ErrChatTooLarge), errors.Is(err, media.ErrChatUnknown):
		return counts, errc(codeChatInvalid, "%s: %v", pathLine(abs), pathLine(err.Error()))
	}
	return counts, errc(codeFileNotFound, "%v", pathLine(err.Error()))
}

// readSignals reads the local signals of src that named lists, one ffmpeg
// run for loudness and one for scene, the chat counts, and the topic
// changes of its transcript segs. A signal it
// cannot read is left out with a note that says why; when none is read
// and the words were left out, the words score after all.
func readSignals(ctx context.Context, src inventory.Source, segs []inventory.Segment, named []media.Signal, chat media.ChatCounts) (media.Signals, []string) {
	sig := media.Signals{NoWords: !slices.Contains(named, media.SignalWords), Parts: map[media.Signal][]float64{}}
	var notes []string
	for _, s := range named {
		var parts []float64
		var err error
		switch s {
		case media.SignalLoudness:
			parts, err = media.Loudness(ctx, src.Path)
		case media.SignalScene:
			parts, err = media.SceneChanges(ctx, src.Path)
		case media.SignalChat:
			parts, err = chatSignal(chat, src.DurationSec)
			if chat.Skipped > 0 {
				notes = append(notes, fmt.Sprintf("chat: %s of the file skipped: broken, or a time before the recording or past 48 hours", plural(chat.Skipped, "line")))
			}
		case media.SignalTopic:
			if sig.Topics = media.TopicChanges(segs); sig.Topics == nil {
				err = errNoTopics
				if len(segs) == 0 {
					err = errTopicNoTranscript
				}
			}
		default:
			continue
		}
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s not used: %s", s, signalWhy(err)))
			continue
		}
		if s != media.SignalTopic {
			sig.Parts[s] = parts
		}
	}
	if len(sig.Beside()) == 0 && sig.NoWords {
		sig.NoWords = false
		notes = append(notes, "no signal could be read, so the words score instead")
	}
	return sig, notes
}

// scoredBy are the signals that scored the moments, in the order of
// media.AllSignals: those the moments name. Evenly spaced windows name none.
func scoredBy(moments []inventory.Moment) []media.Signal {
	named := map[string]bool{}
	for _, m := range moments {
		for _, s := range m.Signals {
			named[s.Signal] = true
		}
	}
	out := []media.Signal{}
	for _, s := range media.AllSignals {
		if named[string(s)] {
			out = append(out, s)
		}
	}
	return out
}

// errNoChat says the chat file holds no message in the recording's time.
var errNoChat = errors.New("the chat file holds no message within the recording")

// Why the topic signal has nothing to score with.
var (
	errNoTopics          = errors.New("the words of the transcript show no change of topic")
	errTopicNoTranscript = errors.New("the recording has no transcript, or no speech in it")
)

// chatSignal is the chat signal of a recording of durationSec seconds
// (unknown when 0): the messages after its end do not count, and it covers
// at most 48 hours (media.SignalSeconds), whatever length the recording
// claims.
func chatSignal(chat media.ChatCounts, durationSec float64) ([]float64, error) {
	counts := chat.PerSecond
	if n := media.SignalSeconds(durationSec); n > 0 {
		counts = append(make([]float64, 0, n), counts[:min(len(counts), n)]...)
		for len(counts) < n {
			counts = append(counts, 0)
		}
	}
	parts := media.ChatParts(counts)
	if parts == nil {
		return nil, errNoChat
	}
	return parts, nil
}

// signalWhy is why a signal could not be read, in words for the note:
// what ffmpeg said stays out.
func signalWhy(err error) string {
	for _, known := range []error{media.ErrNoFFmpeg, media.ErrNoSound, media.ErrNoPicture, media.ErrSilent, media.ErrNoLoudness, media.ErrNoScenes, errNoChat, errNoTopics, errTopicNoTranscript} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "stopped before ffmpeg ended"
	}
	return "ffmpeg failed"
}

// quietIn reads the silences of src's recording for the edges of scored
// moments. When ffmpeg cannot read them, the edges stay on the transcript.
func quietIn(ctx context.Context, src inventory.Source) media.Quiet {
	return func(from, to float64) []media.Span {
		spans, err := media.Silences(ctx, src.Path, from, to)
		if err != nil {
			return nil
		}
		return spans
	}
}

// momentsToCut are the moments of a recording that `clip create` cuts and
// `moment export` writes: the picked ones when there are any, and picked is
// true, else the scored ones.
func momentsToCut(all []inventory.Moment) (cut []inventory.Moment, picked bool) {
	var picks, scored []inventory.Moment
	for _, m := range all {
		if m.Picked {
			picks = append(picks, m)
		} else {
			scored = append(scored, m)
		}
	}
	if len(picks) > 0 {
		return picks, true
	}
	return scored, false
}

// chooseMoments returns the moments `clip create` cuts: the picked ones
// when there are any; else the scored ones already saved, unless rescore;
// else new ones scored from segs in the language lang. The note says which.
func chooseMoments(ctx context.Context, src inventory.Source, segs []inventory.Segment, lang string, rescore bool) ([]inventory.Moment, string, error) {
	existing, err := inventory.ListMoments(ctx, src.ID)
	if err != nil {
		return nil, "", err
	}
	cut, picked := momentsToCut(existing)
	switch {
	case picked:
		return cut, "picked with `trady moment add`", nil
	case len(cut) > 0 && !rescore:
		return cut, "saved by an earlier scoring; `trady moment create " + shellQuote(src.Name) + "` scores again" + nameNote(src.Name), nil
	}
	moments, note, _, err := scoreMoments(ctx, src, segs, lang, media.Signals{})
	return moments, note, err
}

func momentCreate(c call) int {
	src, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	if err := sourceBusy(c.ctx, src); err != nil {
		return c.fail(err)
	}
	named, chatPath, err := momentSignals(c)
	if err != nil {
		return c.fail(err)
	}
	var chat media.ChatCounts
	if chatPath != "" {
		if chat, err = readChat(chatPath); err != nil {
			return c.fail(err)
		}
	}
	var segs []inventory.Segment
	lang := ""
	if t, err := inventory.GetTranscript(c.ctx, src.ID); err == nil {
		segs, lang = t.Segments, t.Language
	} else if !isNotFound(err) {
		return c.fail(storeErr(err))
	}
	var sig media.Signals
	var shown signalsShown
	extra := !slices.Equal(named, []media.Signal{media.SignalWords})
	if extra {
		sig, shown.SignalNotes = readSignals(c.ctx, src, segs, named, chat)
	}
	if c.on("--dry-run") {
		out.P.DryRun()
		existing, err := inventory.ListMoments(c.ctx, src.ID)
		if err != nil {
			return c.fail(storeErr(err))
		}
		clips, err := inventory.ListClips(c.ctx, src.ID)
		if err != nil {
			return c.fail(storeErr(err))
		}
		made, note := scored(c.ctx, src, segs, lang, sig)
		if extra {
			shown.Signals = scoredBy(made)
		}
		made, gone := inventory.MatchWindows(existing, made)
		d := momentCreateData{Source: src.Name, Count: len(made), Moments: made, Selection: note, signalsShown: shown, dryRun: true}
		for _, m := range existing {
			if m.Picked {
				d.PickedCount++
			}
		}
		d.Replaced = len(gone)
		for _, cl := range clips {
			if gone[cl.MomentID] {
				d.ClipsDropped++
			}
		}
		out.P.Print(d)
		return 0
	}
	moments, note, dropped, err := scoreMoments(c.ctx, src, segs, lang, sig)
	if err != nil {
		return c.fail(storeErr(err))
	}
	if extra {
		shown.Signals = scoredBy(moments)
	}
	all, err := inventory.ListMoments(c.ctx, src.ID)
	if err != nil {
		return c.fail(storeErr(err))
	}
	d := momentCreateData{Source: src.Name, Count: len(moments), Moments: moments, Selection: note,
		PickedCount: len(all) - len(moments), ClipsDropped: dropped, signalsShown: shown}
	out.P.Print(d)
	return 0
}

type momentCreateData struct {
	Source      string             `json:"source"`
	Count       int                `json:"count"`
	Moments     []inventory.Moment `json:"moments"`
	Selection   string             `json:"selection"`
	PickedCount int                `json:"picked_count"`
	Replaced    int                `json:"replaced,omitempty"` // a dry run: the scored moments it would remove, those not made again
	// ClipsDropped is how many clip records went (a dry run: would go) with
	// the scored moments not made again; their files stay.
	ClipsDropped int `json:"clip_records_dropped,omitempty"`
	signalsShown
	dryRun bool
}

// signalsShown are the signals of a scoring that --signals or --chat named
// beyond the words; none for the words alone.
type signalsShown struct {
	Signals     []media.Signal `json:"signals,omitempty"`      // the signals that scored the moments
	SignalNotes []string       `json:"signal_notes,omitempty"` // why a named signal was not used, and what was skipped
}

func (d momentCreateData) Text() string {
	notes := ""
	for _, n := range d.SignalNotes {
		notes += "\n" + pathLine(n)
	}
	if d.dryRun {
		return fmt.Sprintf("would score %s of %s, %s; it would remove %s that %s not made again, with %s (files on disk would stay); windows made again keep their IDs and clips; %s would stay",
			plural(d.Count, "moment"), out.SafeText(d.Source), d.Selection, plural(d.Replaced, "scored moment"), map[bool]string{true: "is", false: "are"}[d.Replaced == 1],
			plural(d.ClipsDropped, "clip record"), plural(d.PickedCount, "picked moment")) + notes
	}
	s := fmt.Sprintf("%s of %s, %s%s", plural(d.Count, "moment"), out.SafeText(d.Source), d.Selection, notes)
	if d.Count > 0 { // the text of an empty list says to run this command
		s += "\n" + momentListData{Count: len(d.Moments), Moments: d.Moments}.Text()
	}
	if d.ClipsDropped > 0 {
		s += fmt.Sprintf("\nremoved %s of moments not made again; their files on disk stay", plural(d.ClipsDropped, "clip record"))
	}
	switch {
	case d.PickedCount == 1:
		s += "\n1 picked moment stays, and `trady clip create` cuts only that one"
	case d.PickedCount > 1:
		s += fmt.Sprintf("\n%d picked moments stay, and `trady clip create` cuts only those", d.PickedCount)
	}
	return s
}

// momentAdd records a moment a person or an agent picked. Once a recording
// has picks, `clip create` cuts exactly those.
func momentAdd(c call) int {
	src, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	if err := sourceBusy(c.ctx, src); err != nil {
		return c.fail(err)
	}
	if c.vals["--start"] == "" || c.vals["--end"] == "" {
		return c.fail(c.usage("moment add: give --start SEC and --end SEC"))
	}
	start, err1 := strconv.ParseFloat(c.vals["--start"], 64)
	end, err2 := strconv.ParseFloat(c.vals["--end"], 64)
	if err1 != nil || err2 != nil {
		return c.fail(c.usage("moment add: --start and --end are seconds, such as 30 or 62.5"))
	}
	title := strings.TrimSpace(c.vals["--title"])
	if title == "" {
		title = media.PickTitle
	}
	if p := titleProblem(title); p != "" {
		return c.fail(c.usage("moment add: --title %s", p))
	}
	if err := media.ValidatePick(start, end, src.DurationSec); err != nil {
		return c.fail(c.usage("moment add: %v", err))
	}
	existing, err := inventory.ListMoments(c.ctx, src.ID)
	if err != nil {
		return c.fail(storeErr(err))
	}
	var picked []inventory.Moment
	for _, m := range existing {
		if m.Picked {
			picked = append(picked, m)
		}
	}
	if err := media.ValidatePickAmong(start, end, picked); err != nil {
		return c.fail(c.usage("moment add: %v", err))
	}
	m := inventory.Moment{SourceID: src.ID, Title: title, Category: "picked", Score: 100, StartSec: start, EndSec: end, Picked: true}
	if c.on("--dry-run") {
		out.P.DryRun()
		out.P.Print(momentAddData{Source: src.Name, Moment: m, Next: "trady clip create " + shellQuote(src.Name), dryRun: true})
		return 0
	}
	m, err = inventory.AddMoment(c.ctx, m)
	if err != nil {
		return c.fail(storeErr(err))
	}
	out.P.Print(momentAddData{Source: src.Name, Moment: m, Next: "trady clip create " + shellQuote(src.Name)})
	return 0
}

type momentAddData struct {
	Source string           `json:"source"`
	Moment inventory.Moment `json:"moment"`
	Next   string           `json:"next"`
	dryRun bool
}

func (d momentAddData) Text() string {
	if d.dryRun {
		return fmt.Sprintf("would pick %s, %.1f to %.1f s of %s", out.SafeText(d.Moment.Title), d.Moment.StartSec, d.Moment.EndSec, out.SafeText(d.Source))
	}
	return fmt.Sprintf("picked %s, %.1f to %.1f s of %s (moment %s)\nnext: %s",
		out.SafeText(d.Moment.Title), d.Moment.StartSec, d.Moment.EndSec, out.SafeText(d.Source), shortID(d.Moment.ID), d.Next)
}

func momentList(c call) int {
	src, err := findSource(c)
	if err != nil {
		return c.fail(err)
	}
	n, lerr := c.limit()
	if lerr != nil {
		return c.fail(lerr)
	}
	list, err := inventory.ListMoments(c.ctx, src.ID)
	if err != nil {
		return c.fail(storeErr(err))
	}
	list = limited(list, n)
	out.P.Print(momentListData{Count: len(list), Moments: list, source: src.Name})
	return 0
}

type momentListData struct {
	Count   int                `json:"count"`
	Moments []inventory.Moment `json:"moments"`
	source  string
}

func (d momentListData) Text() string {
	if d.Count == 0 {
		return "no moments yet: trady moment create " + shellQuote(d.source) + nameNote(d.source)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-8s %-6s %-12s %7s %7s  %s\n", "ID", "SCORE", "CATEGORY", "START", "END", "TITLE")
	for _, m := range d.Moments {
		score := strconv.Itoa(m.Score)
		if m.Score == 0 { // a window nothing analysed; a scored one has 1 to 99, a pick 100
			score = "-"
		}
		fmt.Fprintf(&b, "%-8s %-6s %-12s %7.1f %7.1f  %s\n", shortID(m.ID), score, m.Category, m.StartSec, m.EndSec, out.SafeText(m.Title))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// shortID is the part of an ID that lists print; it is enough to name the
// item in a command.
func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// momentRemove removes one moment (ITEM, as `moment list` prints it), the
// picked moments (--picked), or every moment (--all) of a recording. The
// clips cut from them go too; files on disk stay. An AI agent removes more
// than 3 at once only with --yes.
func momentRemove(c call) int {
	picked, all := c.on("--picked"), c.on("--all")
	more := []string{}
	if !picked && !all {
		more = []string{"ITEM"}
	}
	if picked && all {
		return c.fail(c.usage("moment remove: give ITEM, --picked or --all, one of them"))
	}
	src, err := findSource(c, more...)
	if err != nil {
		return c.fail(err)
	}
	if err := sourceBusy(c.ctx, src); err != nil {
		return c.fail(err)
	}
	if picked || all {
		ms, err := inventory.ListMoments(c.ctx, src.ID)
		if err != nil {
			return c.fail(storeErr(err))
		}
		n := len(ms)
		if picked {
			n = 0
			for _, m := range ms {
				if m.Picked {
					n++
				}
			}
		}
		if c.on("--dry-run") {
			return planRemove(c, src, n, map[bool]string{true: "picked moments", false: "moments"}[picked])
		}
		if err := confirmMany(c, n, fmt.Sprintf("moments of %q", src.Name), "trady moment list "+shellQuote(src.Name)); err != nil {
			return c.fail(err)
		}
	}
	d := removedData{Source: src.Name}
	switch {
	case picked:
		d.Removed = "picked moments"
		d.Count, err = inventory.ClearPicks(c.ctx, src.ID)
	case all:
		d.Removed = "moments"
		d.Count, err = inventory.ClearOutput(c.ctx, src.ID)
	default:
		var m inventory.Moment
		if m, err = findMoment(c.ctx, src, c.pos[1]); err != nil {
			return c.fail(err)
		}
		if c.on("--dry-run") {
			return planRemove(c, src, 1, "moment "+shortID(m.ID))
		}
		d.Removed, d.Count = "moment "+m.ID, 1
		err = inventory.RemoveMoment(c.ctx, m.ID)
	}
	if err != nil {
		return c.fail(storeErr(err))
	}
	d.note = fmt.Sprintf("removed %s of %s, with %s clip records; files on disk stay", plural(d.Count, strings.TrimSuffix(d.Removed, "s")), out.SafeText(src.Name), theirs(d.Count))
	if !picked && !all {
		d.note = "removed moment " + shortID(c.pos[1]) + " of " + out.SafeText(src.Name) + ", with its clip records; files on disk stay"
	}
	out.P.Print(d)
	return 0
}

// findMoment finds the moment of src whose ID is item, or starts with item
// when item is at least as long as the IDs lists print.
func findMoment(ctx context.Context, src inventory.Source, item string) (inventory.Moment, error) {
	list, err := inventory.ListMoments(ctx, src.ID)
	if err != nil {
		return inventory.Moment{}, storeErr(err)
	}
	var found []inventory.Moment
	for _, m := range list {
		if m.ID == item || len(item) >= 8 && strings.HasPrefix(m.ID, item) {
			found = append(found, m)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return inventory.Moment{}, errc(codeMomentNotFound, "recording %q has no moment %q", src.Name, item).
			WithHint("see the IDs with `trady moment list " + shellQuote(src.Name) + "`" + nameNote(src.Name))
	}
	return inventory.Moment{}, out.Usage("%q starts %d moment IDs; give more of it", item, len(found))
}

// planRemove prints what a moment remove would take away, and does nothing.
// A dry run is never stopped for the person's yes: it changes nothing.
func planRemove(c call, src inventory.Source, n int, what string) int {
	out.P.DryRun()
	note := fmt.Sprintf("would remove %s of %s, with %s clip records; files on disk would stay", plural(n, strings.TrimSuffix(what, "s")), out.SafeText(src.Name), theirs(n))
	if strings.HasPrefix(what, "moment ") {
		note = "would remove " + what + " of " + out.SafeText(src.Name) + ", with its clip records; files on disk would stay"
	}
	out.P.Print(removedData{Source: src.Name, Removed: what, Count: n, note: note})
	return 0
}

// plural is n with the noun one, or with one+"s" when n is not 1.
func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// theirs is "its" for one thing and "their" for any other number.
func theirs(n int) string {
	if n == 1 {
		return "its"
	}
	return "their"
}

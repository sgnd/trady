package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/sgnd/trady/internal/home"
	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/store"
)

// DefaultModel is the whisper.cpp model file trady looks for under TRADY_HOME/models.
const DefaultModel = "ggml-base.bin"

// WhisperPath finds the whisper.cpp command line tool on PATH.
func WhisperPath() string {
	for _, name := range []string{"whisper-cli", "whisper-cpp"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// ModelTarget is the file trady looks for the model in, even when it is not
// there yet: TRADY_WHISPER_MODEL, or TRADY_HOME/models/ggml-base.bin.
func ModelTarget() string {
	if p := os.Getenv("TRADY_WHISPER_MODEL"); p != "" {
		return p
	}
	d, err := home.Dir()
	if err != nil {
		return filepath.Join("~", ".trady", "models", DefaultModel)
	}
	return filepath.Join(d, "models", DefaultModel)
}

// ModelPath is TRADY_WHISPER_MODEL, or TRADY_HOME/models/ggml-base.bin.
// It returns "" when the file is not there.
func ModelPath() string {
	p := os.Getenv("TRADY_WHISPER_MODEL")
	if p == "" {
		d, err := home.Dir()
		if err != nil {
			return ""
		}
		p = filepath.Join(d, "models", DefaultModel)
	}
	if st, err := os.Stat(p); err != nil || st.IsDir() {
		return ""
	}
	return p
}

// Transcription is what one run of whisper.cpp made.
type Transcription struct {
	Segments []inventory.Segment
	Model    string // the model file's name
	// Language is the language of the speech: the one asked for, else the
	// one whisper.cpp found; "" when neither is known.
	Language string
}

// Transcribe turns the audio of src into timed text with whisper.cpp, in
// the language lang (a code ValidLanguage accepts; "" or auto lets
// whisper.cpp find it). Nothing leaves the machine: ffmpeg and whisper.cpp
// both run locally. With voice, the path of a voice detection model,
// whisper.cpp first leaves out the parts without speech; the times stay
// those of the recording.
func Transcribe(ctx context.Context, src, lang, voice string) (Transcription, error) {
	if lang != "" && !ValidLanguage(lang) {
		return Transcription{}, fmt.Errorf("whisper.cpp knows no language %q", lang)
	}
	ffmpeg, _ := LookPath()
	if ffmpeg == "" {
		return Transcription{}, fmt.Errorf("ffmpeg not found in PATH")
	}
	whisper := WhisperPath()
	if whisper == "" {
		return Transcription{}, fmt.Errorf("whisper-cli not found in PATH")
	}
	model := ModelPath()
	if model == "" {
		return Transcription{}, fmt.Errorf("whisper model not found (set TRADY_WHISPER_MODEL or put %s in TRADY_HOME/models)", DefaultModel)
	}
	dir, err := os.MkdirTemp("", "trady-transcribe-")
	if err != nil {
		return Transcription{}, err
	}
	defer os.RemoveAll(dir)

	wav := filepath.Join(dir, "audio.wav")
	args := append(append([]string{"-y"}, input(src)...), "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", wav)
	if err := run(ctx, "", ffmpeg, args...); err != nil {
		return Transcription{}, err
	}
	base := filepath.Join(dir, "out")
	if err := run(ctx, "", whisper, append(whisperArgs(model, wav, lang, base), voiceArgs(voice)...)...); err != nil {
		return Transcription{}, err
	}
	b, err := os.ReadFile(base + ".json")
	if err != nil {
		return Transcription{}, fmt.Errorf("whisper output: %w", err)
	}
	segs, err := ParseWhisperJSON(b)
	if err != nil {
		return Transcription{}, err
	}
	t := Transcription{Segments: segs, Model: filepath.Base(model), Language: lang}
	if lang == "" || lang == AutoLanguage {
		t.Language = whisperLanguage(b)
	}
	return t, nil
}

// ParseWhisperJSON reads the JSON file that whisper-cli writes with -oj.
// With -ml 1 -sow every entry is one word: the words are grouped into
// sentences, and each segment keeps its word times. Without word entries
// each entry is one segment and has no word times.
func ParseWhisperJSON(b []byte) ([]inventory.Segment, error) {
	var raw struct {
		Transcription []struct {
			Offsets struct {
				From int64 `json:"from"`
				To   int64 `json:"to"`
			} `json:"offsets"`
			Text string `json:"text"`
		} `json:"transcription"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("whisper output: %w", err)
	}
	var entries []inventory.Segment
	oneWord := true
	for _, t := range raw.Transcription {
		text := strings.TrimSpace(t.Text)
		if text == "" || isNoiseTag(text) {
			continue
		}
		if t.Offsets.To <= t.Offsets.From && !isPunctuation(text) {
			continue
		}
		if strings.ContainsAny(text, " \t") {
			oneWord = false
		}
		entries = append(entries, inventory.Segment{
			StartSec: float64(t.Offsets.From) / 1000,
			EndSec:   float64(t.Offsets.To) / 1000,
			Text:     text,
		})
	}
	if oneWord && len(entries) > 0 {
		return groupWords(entries), nil
	}
	segs := []inventory.Segment{}
	for _, e := range entries {
		if e.EndSec > e.StartSec {
			segs = append(segs, e)
		}
	}
	return segs, nil
}

// whisper.cpp marks silence and sound with tags such as [_BEG_], [BLANK_AUDIO]
// and (music): they are not speech.
func isNoiseTag(s string) bool {
	return len(s) > 2 && (s[0] == '[' && s[len(s)-1] == ']' || s[0] == '(' && s[len(s)-1] == ')')
}

func isPunctuation(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return s != ""
}

// Words break into a new segment after a sentence end, or after a pause.
const wordPause = 1.0 // seconds

// A segment longer than segmentSoft ends at its next comma; one that would
// pass segmentHard ends at its longest pause. In seconds.
const (
	segmentSoft = 15.0
	segmentHard = 30.0
)

// groupWords turns per-word entries into sentence segments with word times.
// An entry that is only punctuation joins the word before it. A long span
// without a full stop is cut too (segmentSoft, segmentHard), so a scoring
// window can start inside it.
func groupWords(entries []inventory.Segment) []inventory.Segment {
	var segs []inventory.Segment
	var cur []inventory.Word
	longClause := func() bool {
		last := cur[len(cur)-1]
		return strings.HasSuffix(last.Text, ",") && last.EndSec-cur[0].StartSec >= segmentSoft
	}
	flush := func() {
		if len(cur) == 0 {
			return
		}
		texts := make([]string, len(cur))
		for i, w := range cur {
			texts[i] = w.Text
		}
		segs = append(segs, inventory.Segment{StartSec: cur[0].StartSec, EndSec: cur[len(cur)-1].EndSec, Text: strings.Join(texts, " "), Words: cur})
		cur = nil
	}
	for _, e := range entries {
		if isPunctuation(e.Text) && len(cur) > 0 {
			last := &cur[len(cur)-1]
			last.Text += e.Text
			if e.EndSec > last.EndSec {
				last.EndSec = e.EndSec
			}
			if sentenceEnd(last.Text) || longClause() {
				flush()
			}
			continue
		}
		if len(cur) > 0 && e.StartSec-cur[len(cur)-1].EndSec > wordPause {
			flush()
		}
		cur = append(cur, inventory.Word{Text: e.Text, StartSec: e.StartSec, EndSec: e.EndSec})
		if len(cur) > 1 && e.EndSec-cur[0].StartSec > segmentHard {
			k := longestPause(cur)
			rest := cur[k:]
			cur = cur[:k:k]
			flush()
			cur = rest
		}
		if sentenceEnd(e.Text) || longClause() {
			flush()
		}
	}
	flush()
	return segs
}

// longestPause is the index of the word after the longest pause in words
// (the latest one on a tie), at least 1. words has two or more entries.
func longestPause(words []inventory.Word) int {
	k := 1
	for i := 1; i < len(words); i++ {
		if words[i].StartSec-words[i-1].EndSec >= words[k].StartSec-words[k-1].EndSec {
			k = i
		}
	}
	return k
}

func run(ctx context.Context, dir, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = store.ChildEnv()
	cmd.Dir = dir
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if len(msg) > 500 {
			msg = msg[len(msg)-500:]
		}
		return fmt.Errorf("%s: %w: %s", filepath.Base(name), err, msg)
	}
	return nil
}

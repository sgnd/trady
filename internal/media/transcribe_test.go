package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

func TestParseWhisperJSON(t *testing.T) {
	b := []byte(`{"transcription":[
		{"offsets":{"from":0,"to":2500},"text":" Hello there."},
		{"offsets":{"from":2500,"to":2500},"text":" zero length"},
		{"offsets":{"from":3000,"to":4200},"text":"   "},
		{"offsets":{"from":4200,"to":6000},"text":" Second line"}]}`)
	segs, err := ParseWhisperJSON(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 2 || segs[0].Text != "Hello there." || segs[1].StartSec != 4.2 || segs[1].EndSec != 6 {
		t.Fatalf("got %+v", segs)
	}
	if _, err := ParseWhisperJSON([]byte("nope")); err == nil {
		t.Fatal("bad JSON: want error")
	}
}

func TestSRT(t *testing.T) {
	segs := []inventory.Segment{
		{StartSec: 5, EndSec: 9, Text: "before and inside"},
		{StartSec: 12, EndSec: 13.5, Text: "inside"},
		{StartSec: 100, EndSec: 101, Text: "after"},
	}
	got := SRT(segs, []Span{{8, 3608}})
	want := "1\n00:00:00,000 --> 00:00:01,000\nbefore and inside\n\n" +
		"2\n00:00:04,000 --> 00:00:05,500\ninside\n\n" +
		"3\n00:01:32,000 --> 00:01:33,000\nafter\n\n"
	if got != want {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
	if SRT(segs, []Span{{200, 245}}) != "" {
		t.Fatal("window with no speech: want empty")
	}
	if srtTime(3725.5) != "01:02:05,500" {
		t.Fatalf("srtTime: %s", srtTime(3725.5))
	}
}

// TestCutWithCaptions renders a real clip. CI sets TRADY_REQUIRE_FFMPEG=1
// so the test runs there; elsewhere it is skipped when ffmpeg is missing.
func TestCutWithCaptions(t *testing.T) {
	ffmpeg, _ := LookPath()
	if ffmpeg == "" {
		if os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
			t.Fatal("ffmpeg is required here")
		}
		t.Skip("ffmpeg not installed")
	}
	freshFilters(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "sample with space.mp4")
	gen := exec.Command(ffmpeg, "-y", "-f", "lavfi", "-i", "testsrc=size=320x240:rate=25:duration=6",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=6", "-shortest",
		"-c:v", "libx264", "-c:a", "aac", src)
	if b, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("make sample: %v\n%s", err, b)
	}
	probe, err := Probe(context.Background(), src)
	if err != nil || probe.DurationSec < 5 {
		t.Fatalf("probe: %+v, %v", probe, err)
	}
	clip := filepath.Join(dir, "out", "clip.mp4")
	srt := SRT([]inventory.Segment{{StartSec: 1, EndSec: 3, Text: "Hello: it's 'quoted'"}}, []Span{{1, 4}})
	res, err := Cut(context.Background(), CutJob{Src: src, Parts: []Span{{1, 4}}, Out: clip, Frame: FrameOriginal, Captions: Captions{SRT: srt, Burn: true}})
	if err == nil && !res.Burned && os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
		t.Fatal("CI's ffmpeg has libass: captions must be burned in")
	}
	if err != nil {
		if strings.Contains(err.Error(), "subtitles") && os.Getenv("TRADY_REQUIRE_FFMPEG") != "1" {
			t.Skip("this ffmpeg has no subtitles filter (libass)")
		}
		t.Fatal(err)
	}
	got, err := Probe(context.Background(), clip)
	if err != nil || got.DurationSec < 2.5 || got.DurationSec > 3.5 {
		t.Fatalf("clip: %+v, %v", got, err)
	}
}

// TestCutWithWordCaptions burns word-by-word captions with a real ffmpeg. It
// runs where TRADY_REQUIRE_FFMPEG=1 (CI) and is skipped when ffmpeg or its
// ass filter (libass) is missing.
func TestCutWithWordCaptions(t *testing.T) {
	ffmpeg, _ := LookPath()
	if ffmpeg == "" {
		if os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
			t.Fatal("ffmpeg is required here")
		}
		t.Skip("ffmpeg not installed")
	}
	freshFilters(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "sample.mp4")
	gen := exec.Command(ffmpeg, "-y", "-f", "lavfi", "-i", "testsrc=size=320x240:rate=25:duration=6",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=6", "-shortest",
		"-c:v", "libx264", "-c:a", "aac", src)
	if b, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("make sample: %v\n%s", err, b)
	}
	segs := []inventory.Segment{{StartSec: 1, EndSec: 3, Text: "Hello there friend", Words: []inventory.Word{
		{Text: "Hello", StartSec: 1, EndSec: 1.6}, {Text: "there", StartSec: 1.6, EndSec: 2.2}, {Text: "friend.", StartSec: 2.2, EndSec: 3}}}}
	clip := filepath.Join(dir, "out", "clip.mp4")
	caps := Captions{ASS: ASS(segs, []Span{{1, 4}}, 320, 240, DefaultStyle), Burn: true}
	res, err := Cut(context.Background(), CutJob{Src: src, Parts: []Span{{1, 4}}, Out: clip, Frame: FrameOriginal, Captions: caps})
	if err == nil && !res.Burned && os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
		t.Fatal("CI's ffmpeg has libass: captions must be burned in")
	}
	if err != nil {
		if strings.Contains(err.Error(), "ass") && os.Getenv("TRADY_REQUIRE_FFMPEG") != "1" {
			t.Skip("this ffmpeg has no ass filter (libass)")
		}
		t.Fatal(err)
	}
	got, err := Probe(context.Background(), clip)
	if err != nil || got.DurationSec < 2.5 || got.DurationSec > 3.5 {
		t.Fatalf("clip: %+v, %v", got, err)
	}
}

func TestSRTDropsStyleTags(t *testing.T) {
	segs := []inventory.Segment{{StartSec: 0, EndSec: 2, Text: `{\fs200\alpha&HFF&}hidden <font color="red">red</font> a\Nb`}}
	lines := strings.Split(SRT(segs, []Span{{0, 2}}), "\n")
	got := lines[2] // the caption text line, after the number and the times
	for _, bad := range []string{"{", "}", "<", ">", `\`} {
		if strings.Contains(got, bad) {
			t.Fatalf("caption keeps %q: %q", bad, got)
		}
	}
	if !strings.Contains(got, "hidden") || !strings.Contains(got, "red") {
		t.Fatalf("caption lost its words: %q", got)
	}
}

// TestTranscribeReal runs ffmpeg and whisper-cli on speech made by espeak-ng.
// CI sets TRADY_REQUIRE_WHISPER=1 and TRADY_TEST_SPEECH to such a file;
// elsewhere the test is skipped.
func TestTranscribeReal(t *testing.T) {
	speech := os.Getenv("TRADY_TEST_SPEECH")
	if speech == "" || WhisperPath() == "" || ModelPath() == "" {
		if os.Getenv("TRADY_REQUIRE_WHISPER") == "1" {
			t.Fatal("whisper-cli, a model and TRADY_TEST_SPEECH are required here")
		}
		t.Skip("whisper-cli, a model or TRADY_TEST_SPEECH missing")
	}
	tr, err := Transcribe(context.Background(), speech, "", "")
	if err != nil {
		t.Fatal(err)
	}
	// whisper.cpp says in its JSON which language it found
	if !ValidLanguage(tr.Language) {
		t.Errorf("language %q: want the code whisper.cpp found", tr.Language)
	}
	model := tr.Model
	var text strings.Builder
	for _, s := range tr.Segments {
		text.WriteString(strings.ToLower(s.Text) + " ")
	}
	if model == "" || !strings.Contains(text.String(), "clip") {
		t.Fatalf("model %q, transcript %q: want the word clip", model, text.String())
	}
}

// TestTranscribeVoiceReal runs whisper-cli with its voice detection on
// speech between two silences of 15 seconds: the words keep their times in
// the recording, and silence alone gives no text. CI has the model
// (TRADY_VAD_MODEL); elsewhere the test is skipped without one.
func TestTranscribeVoiceReal(t *testing.T) {
	speech, voice, ctx := os.Getenv("TRADY_TEST_SPEECH"), VoiceModelPath(), context.Background()
	if speech == "" || voice == "" || ModelPath() == "" || !WhisperHasVoice(ctx) {
		if os.Getenv("TRADY_REQUIRE_WHISPER") == "1" {
			t.Fatal("a whisper-cli with voice detection, both models and TRADY_TEST_SPEECH are required here")
		}
		t.Skip("whisper-cli with voice detection, a model or TRADY_TEST_SPEECH missing")
	}
	ffmpeg, _ := LookPath()
	make := func(name string, args ...string) string {
		t.Helper()
		file := filepath.Join(t.TempDir(), name)
		if b, err := exec.Command(ffmpeg, append(append([]string{"-y"}, args...), file)...).CombinedOutput(); err != nil {
			t.Fatalf("make %s: %v\n%s", name, err, b)
		}
		return file
	}
	said, err := Probe(ctx, speech)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := Transcribe(ctx, make("between.wav", "-i", speech, "-vn", "-af", "adelay=15000:all=1,apad=pad_dur=15"), "en", voice)
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, s := range tr.Segments {
		text.WriteString(strings.ToLower(s.Text) + " ")
		if s.StartSec < 14 || s.StartSec > 16+said.DurationSec {
			t.Errorf("%q starts at %.2f s; the speech is from 15 to %.2f s", s.Text, s.StartSec, 15+said.DurationSec)
		}
	}
	if !strings.Contains(text.String(), "clip") {
		t.Errorf("transcript %q: want the word clip", text.String())
	}
	tr, err = Transcribe(ctx, make("silence.wav", "-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono:d=20"), "en", voice)
	if err != nil || len(tr.Segments) != 0 {
		t.Errorf("silence: %+v, %v; want no text", tr.Segments, err)
	}
}

// With voice detection whisper.cpp stretches the last word before a part it
// left out to the next speech: the word ends where the silence starts, and
// a full stop of its own with it. Times of a transcription without it stay.
func TestVoiceWordsEndAtTheSilence(t *testing.T) {
	b := []byte(`{"transcription":[
		{"offsets":{"from":18000,"to":18600},"text":" the"},
		{"offsets":{"from":18600,"to":31330},"text":" end"},
		{"offsets":{"from":19500,"to":31330},"text":"."},
		{"offsets":{"from":31330,"to":32000},"text":" Next"},
		{"offsets":{"from":32000,"to":33000},"text":" one."}]}`)
	ends := func(silent []Span) []float64 {
		segs, err := parseWhisper(b, silent)
		if err != nil || len(segs) != 2 || segs[0].Text != "the end." || segs[1].StartSec != 31.33 {
			t.Fatalf("%+v, %v", segs, err)
		}
		return []float64{segs[0].Words[0].EndSec, segs[0].EndSec, segs[0].Words[1].EndSec, segs[1].EndSec}
	}
	// the short silence at 18.7 s is a stop inside the word
	if got := ends([]Span{{18.7, 18.9}, {19.1, 31.2}}); !nearAll(got, []float64{18.6, 19.25, 19.25, 33}) {
		t.Errorf("with the silences: %v", got)
	}
	if got := ends(nil); !nearAll(got, []float64{18.6, 31.33, 31.33, 33}) {
		t.Errorf("without: %v", got)
	}
}

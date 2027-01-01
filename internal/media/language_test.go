package media

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

// --language takes the codes whisper.cpp knows, as written there, and
// auto; anything else (a name, upper case, an argument smuggled in) is not
// a language.
func TestValidLanguage(t *testing.T) {
	for _, code := range []string{"auto", "en", "id", "ms", "jw", "su", "haw", "yue"} {
		if !ValidLanguage(code) {
			t.Errorf("%q: want a language", code)
		}
	}
	for _, code := range []string{"", "ID", "En", "xx", "indonesian", "en ", "-l", "en;rm", "id\n"} {
		if ValidLanguage(code) {
			t.Errorf("%q: want not a language", code)
		}
	}
	// whisper.cpp knows 100 languages (99, and yue since large-v3)
	if len(Languages) != 100 || slices.Contains(Languages, "auto") {
		t.Errorf("%d languages %v; want the 100 codes of whisper.cpp", len(Languages), Languages)
	}
}

// The language goes to whisper-cli as its own argument after -l; without
// one it is auto, as before.
func TestWhisperArgs(t *testing.T) {
	cases := map[string][]string{
		"":     {"-m", "m.bin", "-f", "a.wav", "-l", "auto", "-ml", "1", "-sow", "-oj", "-of", "out"},
		"auto": {"-m", "m.bin", "-f", "a.wav", "-l", "auto", "-ml", "1", "-sow", "-oj", "-of", "out"},
		"id":   {"-m", "m.bin", "-f", "a.wav", "-l", "id", "-ml", "1", "-sow", "-oj", "-of", "out"},
	}
	for lang, want := range cases {
		if got := whisperArgs("m.bin", "a.wav", lang, "out"); !slices.Equal(got, want) {
			t.Errorf("%q: args %q, want %q", lang, got, want)
		}
	}
}

// whisper-cli says in its JSON which language it transcribed; a value that
// is not a known code is not trusted.
func TestWhisperLanguage(t *testing.T) {
	cases := map[string]string{
		`{"result":{"language":"id"},"transcription":[]}`: "id",
		`{"result":{"language":"en"}}`:                    "en",
		`{"transcription":[]}`:                            "",
		`{"result":{"language":"zz"}}`:                    "",
		`{"result":{"language":"auto"}}`:                  "",
		`nope`:                                            "",
	}
	for in, want := range cases {
		if got := whisperLanguage([]byte(in)); got != want {
			t.Errorf("%s: language %q, want %q", in, got, want)
		}
	}
}

// English scores stay what they were before languages: the values were
// taken from main and checked by hand on the first row (three cue words in
// three categories 18, a question 5, 0.6 words a second 3, a question at
// the start 6: 40+18+5+3+6 = 72). A transcript without a language, or one
// made with auto that has no language, scores in English.
func TestScoreTextEnglishUnchanged(t *testing.T) {
	cases := []struct {
		text  string
		score float64
		cat   string
	}{
		{"Why does everyone get this wrong?", 72, "hot take"},
		{"Honestly, the secret is simple. Stop doing the first step and learn the rule.", 95, "informational"},
		{"When I was young, one day it suddenly happened.", 68.5, "story"},
		{"It saved me 40 percent of my time!", 58, "informational"},
		{"We talked about the weather a bit.", 43.5, "story"},
		{"Kenapa semua orang salah?", 53, "story"},
	}
	for _, lang := range []string{"", "auto", "en"} {
		for _, c := range cases {
			score, cat := scoreText(c.text, 10, cuesFor(lang))
			if score != c.score || cat != c.cat {
				t.Errorf("%q in %q: %v %q, want %v %q", c.text, lang, score, cat, c.score, c.cat)
			}
		}
	}
}

// The moments of an English talk are the ones picked before other languages
// came; the segments touch and have no word times, so the edges are theirs.
func TestScoreMomentsEnglishUnchanged(t *testing.T) {
	var lines []string
	for i := 0; i < 12; i++ {
		lines = append(lines, "We talked about the weather a bit.")
	}
	lines = append(lines, "Why does everyone get this wrong?", "Honestly, the secret is simple.",
		"Stop doing the first step and learn the rule.", "It saved me 40 percent of my time!")
	for i := 0; i < 12; i++ {
		lines = append(lines, "And then we had some lunch.")
	}
	want := []inventory.Moment{
		{SourceID: "p", Title: "Why does everyone get this wrong?", Category: "informational", Score: 99, StartSec: 60, EndSec: 100},
		{SourceID: "p", Title: "And then we had some lunch.", Category: "story", Score: 70, StartSec: 100, EndSec: 120},
		{SourceID: "p", Title: "And then we had some lunch.", Category: "story", Score: 70, StartSec: 120, EndSec: 140},
	}
	for _, lang := range []string{"", "auto", "en"} {
		if got := ScoreMoments("p", talk(lines...), lang, 3, nil, Signals{}); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: moments\n%+v\nwant\n%+v", lang, got, want)
		}
	}
}

// Indonesian cue words count in a transcript in Indonesian, by category,
// also with the particles -nya, -lah, -kah and -pun on them; in English they
// count for nothing.
func TestScoreTextIndonesianCues(t *testing.T) {
	cases := []struct {
		text string
		cat  string
		hits int // cue words that count, at most 4 in each category
	}{
		{"Jujur, itu salah besar, padahal semua bilang benar, tapi keliru.", "hot take", 4},
		{"Bagaimana caranya? Langkah pertama itu penting.", "informational", 4},
		{"Waktu itu saya ingat, tiba-tiba semuanya terjadi.", "story", 4},
		{"Rahasianya sederhana, intinya paling gampang.", "quotable", 4},
		{"Kenapa semua orang salah?", "hot take", 3},
		{"Kami makan siang di warung dekat rumah.", "story", 0},
	}
	for _, c := range cases {
		idScore, idCat := scoreText(c.text, 10, cuesFor("id"))
		neutral, _ := scoreText(c.text, 10, cuesFor("de"))
		if idCat != c.cat {
			t.Errorf("%q: category %q, want %q", c.text, idCat, c.cat)
		}
		if idScore-neutral != float64(c.hits*6) {
			t.Errorf("%q: cue words add %v, want %d hits (%d)", c.text, idScore-neutral, c.hits, c.hits*6)
		}
		if en, _ := scoreText(c.text, 10, cuesFor("en")); en != neutral {
			t.Errorf("%q: the English list adds %v to Indonesian text", c.text, en-neutral)
		}
	}
}

// In an Indonesian talk the cue words raise the windows that hold them:
// with the Indonesian list the moment is the part with cue words; without
// a list every window scores the same but for its cue words.
func TestScoreMomentsIndonesian(t *testing.T) {
	var lines []string
	for i := 0; i < 12; i++ {
		lines = append(lines, "Kami makan siang di warung dekat rumah.")
	}
	lines = append(lines,
		"Jujur saja, rahasianya sangat sederhana sekali.",
		"Jangan lupa langkah pertama dan aturan utama.",
		"Tiba-tiba semua orang paham cara yang benar.",
		"Intinya itu kunci yang paling penting buat kita.",
	)
	for i := 0; i < 12; i++ {
		lines = append(lines, "Kami minum teh di teras rumah nenek.")
	}
	ms := ScoreMoments("p", talk(lines...), "id", 1, nil, Signals{})
	if len(ms) != 1 || ms[0].StartSec > 60 || ms[0].EndSec < 79.75 {
		t.Fatalf("id: moments %+v; want one over the cue words, 60 to 79.75 s", ms)
	}
	if ms[0].Category == "story" {
		t.Errorf("id: moment %+v has no category from its cue words", ms[0])
	}
	neutral := ScoreMoments("p", talk(lines...), "de", 1, nil, Signals{})
	if len(neutral) != 1 || neutral[0].Score >= ms[0].Score {
		t.Errorf("no list: moments %+v; want one that scores below %d", neutral, ms[0].Score)
	}
}

// A language without a list scores by the rules that need no words: the
// question, the exclamation, the number and the pace; its category is
// story, as for a window without cue words today.
func TestScoreTextWithoutAList(t *testing.T) {
	for _, lang := range []string{"de", "ja", "zz"} {
		if HasCueWords(lang) {
			t.Errorf("%q: want no cue words", lang)
		}
		// 72 in English, less the three cue words (18)
		if score, cat := scoreText("Why does everyone get this wrong?", 10, cuesFor(lang)); score != 54 || cat != "story" {
			t.Errorf("%q: %v %q, want 54 story", lang, score, cat)
		}
	}
	for _, lang := range []string{"", "auto", "en", "id"} {
		if !HasCueWords(lang) {
			t.Errorf("%q: want cue words", lang)
		}
	}
	if got := CueLanguages(); !slices.Equal(got, []string{"en", "id"}) {
		t.Errorf("cue languages %v, want en and id", got)
	}
}

// Transcribe refuses a language whisper.cpp does not know before it runs
// any program, so a bad value never reaches whisper-cli.
func TestTranscribeRefusesAnUnknownLanguage(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := Transcribe(t.Context(), "talk.mp4", "xx", "")
	if err == nil || !strings.Contains(err.Error(), `no language "xx"`) {
		t.Fatalf("err %v, want one that names the language", err)
	}
}

// Only the Indonesian particles count after a cue word, one of them, right
// after it: another suffix, two particles, or a particle in front is a
// different word.
func TestCueMatchTakesOnlyTheParticles(t *testing.T) {
	id := cuesFor("id").endings
	cases := []struct {
		word, cue string
		want      bool
	}{
		{"rahasia", "rahasia", true},
		{"rahasianya", "rahasia", true},
		{"pentinglah", "penting", true},
		{"apakah", "apa", true},
		{"pertamapun", "pertama", true},
		{"rahasiakan", "rahasia", false},
		{"tipe", "tip", false},
		{"rahasiakahnya", "rahasia", false},
		{"kahrahasia", "rahasia", false},
		{"punkunci", "kunci", false},
		{"rahasiany", "rahasia", false},
		{"rahasi", "rahasia", false},
		{"kah", "rahasia", false},
	}
	for _, c := range cases {
		if got := cueMatch(c.word, c.cue, id); got != c.want {
			t.Errorf("%q against %q: %v, want %v", c.word, c.cue, got, c.want)
		}
	}
	// English takes no endings: a cue word counts as it is only
	if cueMatch("rules", "rule", cuesFor("en").endings) || cueMatch("rulenya", "rule", cuesFor("en").endings) {
		t.Error("English: a cue word with an ending counts")
	}
}

// The words plain Indonesian talk uses all the time (connectors such as
// tapi and terus, everyday emphasis such as banget and sekali, fillers
// such as maksudnya and soalnya) are not cue words, so ordinary speech
// scores as it would without a list; a hook sentence gets three cue words
// or more.
func TestIndonesianPlainTalkScoresLow(t *testing.T) {
	plain := []string{
		"Terus kami makan dulu, tapi nasinya enak banget karena masih hangat.",
		"Maksudnya ya kemarin itu kami pulang lalu tidur sebentar.",
		"Soalnya hujan terus, jadi kami di rumah saja sekali ini.",
		"Kemudian dia bilang, namun besok mungkin sangat sibuk.",
		"Tetapi caranya ya begitu, dia datang terus pulang lagi.",
	}
	for _, s := range plain {
		idScore, _ := scoreText(s, 10, cuesFor("id"))
		neutral, _ := scoreText(s, 10, cuesFor("de"))
		// caranya is one cue word (cara), which a how-to sentence may hold
		if idScore-neutral > 6 {
			t.Errorf("plain %q: cue words add %v, want at most one (6)", s, idScore-neutral)
		}
	}
	hooks := []string{
		"Jujur, ini kesalahan paling besar yang semua orang lakukan.",
		"Kenapa langkah pertama itu kuncinya?",
		"Tiba-tiba semuanya terjadi, dan akhirnya saya ingat rahasianya.",
		"Jangan pernah percaya, padahal faktanya justru sederhana.",
	}
	for _, s := range hooks {
		idScore, _ := scoreText(s, 10, cuesFor("id"))
		neutral, _ := scoreText(s, 10, cuesFor("de"))
		if idScore-neutral < 18 {
			t.Errorf("hook %q: cue words add %v, want three or more (18)", s, idScore-neutral)
		}
	}
}

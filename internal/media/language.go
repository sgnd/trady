package media

import (
	"encoding/json"
	"slices"
	"sort"
)

// AutoLanguage lets whisper.cpp find the language of the speech itself.
const AutoLanguage = "auto"

// Languages are the language codes whisper.cpp knows, in its own order:
// the codes `whisper-cli -l` takes besides auto.
var Languages = []string{
	"en", "zh", "de", "es", "ru", "ko", "fr", "ja", "pt", "tr",
	"pl", "ca", "nl", "ar", "sv", "it", "id", "hi", "fi", "vi",
	"he", "uk", "el", "ms", "cs", "ro", "da", "hu", "ta", "no",
	"th", "ur", "hr", "bg", "lt", "la", "mi", "ml", "cy", "sk",
	"te", "fa", "lv", "bn", "sr", "az", "sl", "kn", "et", "mk",
	"br", "eu", "is", "hy", "ne", "mn", "bs", "kk", "sq", "sw",
	"gl", "mr", "pa", "si", "km", "sn", "yo", "so", "af", "oc",
	"ka", "be", "tg", "sd", "gu", "am", "yi", "lo", "uz", "fo",
	"ht", "ps", "tk", "nn", "mt", "sa", "lb", "my", "bo", "tl",
	"mg", "as", "tt", "haw", "ln", "ha", "ba", "jw", "su", "yue",
}

// ValidLanguage says whether code is auto or a code in Languages, written
// exactly as there.
func ValidLanguage(code string) bool {
	return code == AutoLanguage || slices.Contains(Languages, code)
}

// whisperArgs are the arguments of whisper-cli for one transcription: the
// language is its own argument after -l, auto when lang is "".
func whisperArgs(model, wav, lang, base string) []string {
	if lang == "" {
		lang = AutoLanguage
	}
	return []string{"-m", model, "-f", wav, "-l", lang, "-ml", "1", "-sow", "-oj", "-of", base}
}

// whisperLanguage is the language whisper-cli says it transcribed in its
// JSON output, or "" when it says none or a code Trady does not know.
func whisperLanguage(b []byte) string {
	var raw struct {
		Result struct {
			Language string `json:"language"`
		} `json:"result"`
	}
	if json.Unmarshal(b, &raw) != nil || !slices.Contains(Languages, raw.Result.Language) {
		return ""
	}
	return raw.Result.Language
}

// cueList holds the words that often mark a moment worth sharing in one
// language, by category, and the endings a word may carry and still count
// (Indonesian particles such as -nya).
type cueList struct {
	words   map[string][]string
	endings []string
}

// categories are the moment categories, in the order a tie is settled.
var categories = []string{"hot take", "informational", "story", "quotable"}

// cueLists are the cue words of each language that has them.
var cueLists = map[string]cueList{
	"en": {words: map[string][]string{
		"hot take":      {"wrong", "never", "always", "honestly", "truth", "overrated", "underrated", "mistake", "stop", "hate", "unpopular"},
		"informational": {"how", "why", "step", "tip", "learn", "because", "means", "percent", "number", "first", "second"},
		"story":         {"when i", "i was", "remember", "then", "suddenly", "happened", "story", "years ago", "one day"},
		"quotable":      {"secret", "key", "best", "worst", "most", "everyone", "nobody", "simple", "rule"},
	}},
	// Indonesian as people speak it: strong opinion and contrast, question
	// words, steps and numbers, the words that start or turn a story, and
	// superlatives; standard and spoken forms where speech uses both. Words
	// plain talk uses all the time are left out, so ordinary speech does not
	// score high: the connectors tapi, tetapi, namun, terus, lalu and
	// kemudian, the everyday emphasis banget, sangat and sekali, and dulu,
	// karena, soal(nya) and maksud(nya).
	"id": {words: map[string][]string{
		"hot take": {"salah", "keliru", "kesalahan", "jangan", "tidak pernah", "nggak pernah", "gak pernah", "selalu",
			"jujur", "sebenarnya", "faktanya", "berlebihan", "diremehkan", "berhenti", "benci", "bohong",
			"padahal", "justru", "malah"},
		"informational": {"bagaimana", "gimana", "kenapa", "mengapa", "cara", "langkah", "tip", "tips", "belajar",
			"arti", "contoh", "misal", "persen", "ribu", "juta", "miliar", "pertama", "kedua", "ketiga"},
		"story": {"waktu itu", "pas itu", "ingat", "inget", "tiba-tiba", "terjadi", "kejadian", "cerita",
			"suatu hari", "akhirnya"},
		"quotable": {"rahasia", "kunci", "terbaik", "terburuk", "paling", "semua orang", "tidak ada yang",
			"nggak ada yang", "sederhana", "simpel", "aturan", "inti", "pokoknya", "yang penting"},
	}, endings: []string{"nya", "lah", "kah", "pun"}},
}

// cuesFor is the cue list a transcript in lang is scored with. A
// transcript without a language, or made with auto before Trady kept the
// language, is scored in English, as before languages; a language without
// a list gets none, and only the rules that need no words count.
func cuesFor(lang string) cueList {
	if lang == "" || lang == AutoLanguage {
		lang = "en"
	}
	return cueLists[lang]
}

// HasCueWords says whether a transcript in lang is scored with cue words.
func HasCueWords(lang string) bool { return cuesFor(lang).words != nil }

// CueLanguages are the languages that have cue words, sorted.
func CueLanguages() []string {
	out := make([]string, 0, len(cueLists))
	for lang := range cueLists {
		out = append(out, lang)
	}
	sort.Strings(out)
	return out
}

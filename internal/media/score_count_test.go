package media

import (
	"math/rand/v2"
	"strings"
	"testing"
	"unicode"
)

// slowScore scores a window by reading its whole text, the plain form of
// the rules that cueCounts adds up.
func slowScore(text string, dur float64, cues cueList) (float64, string) {
	words := strings.Fields(strings.ToLower(text))
	for i, w := range words {
		words[i] = strings.TrimFunc(w, notLetter)
	}
	score, best, bestHits := baseScore, "story", 0
	for _, cat := range categories {
		hits := 0
		for _, cue := range cues.words[cat] {
			p := strings.Fields(cue)
			for i := 0; i+len(p) <= len(words); i++ {
				if phraseAt(words[i:], p, cues.endings) {
					hits++
				}
			}
		}
		score += float64(min(hits, 4)) * 6
		if hits > bestHits {
			best, bestHits = cat, hits
		}
	}
	score += float64(min(strings.Count(text, "?"), 2)) * 5
	score += float64(min(strings.Count(text, "!"), 2)) * 3
	if strings.IndexFunc(text, unicode.IsDigit) >= 0 {
		score += 5
	}
	score += min(float64(len(words))/dur, 3) * 5
	if strings.HasSuffix(firstSentence(text), "?") {
		score += 6
	}
	return score, best
}

// Any window has the score and category its whole text gives, also when a
// cue phrase runs over the edge of a segment or of the window.
func TestCountsScoreAsTheWholeText(t *testing.T) {
	bits := []string{"why", "years", "ago", "tidak", "ada", "yang", "when", "i", "was", "rahasianya", "7", "stop!", "no.", "is it?", "one", "day", "...", "", "plain"}
	r := rand.New(rand.NewPCG(1, 2)) // #nosec G404 -- test input, the same each run
	for _, lang := range []string{"en", "id", "de"} {
		cues := cuesFor(lang)
		for range 200 {
			texts := make([]string, 2+r.IntN(8))
			for i := range texts {
				var words []string
				for range r.IntN(5) {
					words = append(words, bits[r.IntN(len(bits))])
				}
				texts[i] = strings.Join(words, " ")
			}
			from := r.IntN(len(texts) - 1)
			end := from + 1 + r.IntN(len(texts)-from-1)
			texts[end-1] += " end." // a window ends on a sentence end
			got, cat := countCues(texts, cues).score(from, end, 7)
			if want, wantCat := slowScore(strings.Join(texts[from:end], " "), 7, cues); got != want || cat != wantCat {
				t.Fatalf("%s %q from %d to %d: %v %s, want %v %s", lang, texts, from, end, got, cat, want, wantCat)
			}
		}
	}
}

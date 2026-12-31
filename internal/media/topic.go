package media

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/sgnd/trady/internal/inventory"
)

// How a topic change is looked for. The words of topicSide seconds before
// an edge between two segments are compared with those after it, at most
// topicMost words a side; a side with fewer than topicLeast says nothing.
// An edge is a change only when no other within topicNear seconds shares
// fewer words. topicGaps bounds the edges looked at on each side, so a
// file with very many short cues stays fast.
const (
	topicSide  = 45.0
	topicNear  = minClip
	topicMost  = 150
	topicLeast = 12
	topicGaps  = 100
)

// The dip in shared words, 0 to 1, that is no change (the noise of one
// topic) and the dip that is a clear one.
const (
	topicNoise = 0.15
	topicClear = 0.35
)

// commonWords are the words of Indonesian and English that any topic uses,
// so sharing them says nothing. Both languages are one list: people mix
// them, and a transcript need not name its language.
var commonWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`
		a about after again all also always am an and any are aren't around as at back be because been before being
		but by can can't come could did didn't do does doesn't doing don't down each else even ever every everyone
		everything few first for from get give go going gonna good got had has have he her here him his how i i'd i'll
		i'm i've if in into is isn't it it's its just kind know last less let let's like little look lot make many may
		maybe me mean more most much must my never new next no not nothing now of off oh ok okay on once one only or
		other our out over people put quite really right said same say see she should so some something still such
		take tell than that that's the their them then there there's these they they're thing think this those three
		through time to today too two uh um under until up us use very want was wasn't way we we'll we're we've well
		were what what's when where which while who why will with won't would yeah yes yet you you'll you're you've your

		ada adalah aja akan aku anda apa apakah atau bagaimana bagi bahwa baik banget banyak baru beberapa begini
		begitu belum benar berapa berarti biar bikin bisa boleh buat bukan cara cuma dalam dan dapat dari demikian
		dengan di dia dong dua dulu gak ga gimana gitu gini hal hanya harus hari hingga ini itu iya jadi jangan juga
		kadang kalau kalo kami kamu kan karena kata kayak ke kebanyakan kemudian kenapa kepada ketika kita kok kurang
		lagi lain lalu lebih lho loh lah mah maka malah mana masih mau memang mereka mulai mungkin namun nah nanti
		nggak nih oke oleh orang pada paling para pas pasti pernah pun punya saat saja saling sama sampai sampe sangat
		satu saya sebagai sebelum sebuah secara sedang sehingga sekali sekarang selalu seluruh semua seperti sering
		serta sesuatu setelah setiap siapa sih suatu sudah supaya tahu tapi tau telah tentang terlalu terus tetap
		tetapi tiap tidak tiga tuh udah untuk waktu ya yaitu yang`) {
		m[w] = true
	}
	return m
}()

// topicWord is a spoken word as topics are compared by it: lower case,
// without the punctuation around it, an Indonesian ending (-nya, -lah,
// -kah, -pun) or an English 's or plural s; "" when any topic uses it.
func topicWord(w string) string {
	w = strings.ReplaceAll(strings.TrimFunc(strings.ToLower(w), notLetter), "’", "'")
	if commonWords[w] {
		return ""
	}
	for _, end := range []string{"nya", "lah", "kah", "pun", "'s", "s"} {
		if stem, ok := strings.CutSuffix(w, end); ok && utf8.RuneCountInString(stem) >= 3 {
			w = stem
			break
		}
	}
	if commonWords[w] || utf8.RuneCountInString(w) < 2 {
		return ""
	}
	return w
}

// TopicChanges says how clearly the topic changes at each edge of the
// segments: entry k is the edge before segs[k], and the last one the end;
// 0 is no change and 1 a clear one. It needs no model: where the words
// said before an edge and after it have less in common than those around
// the edges near it, the talk moved on (the idea of TextTiling). The start
// and the end of the recording are no change. It returns nil when it finds
// none.
func TopicChanges(segs []inventory.Segment) []float64 {
	n := len(segs)
	// the words of each segment as numbers, one after the other;
	// segs[k] has words[from[k]:from[k+1]]
	ids := map[string]int{}
	var words []int
	from := make([]int, n+1)
	for k, s := range segs {
		for _, w := range strings.Fields(s.Text) {
			if w = topicWord(w); w == "" {
				continue
			}
			id, ok := ids[w]
			if !ok {
				id = len(ids)
				ids[w] = id
			}
			words = append(words, id)
		}
		from[k+1] = len(words)
	}
	shared := sharedWords(segs, words, from, len(ids))
	changes := make([]float64, n+1)
	found := false
	for k := 1; k < n; k++ {
		if shared[k] < 0 {
			continue
		}
		before, lowest := topicPeak(segs, shared, k, -1)
		after, low := topicPeak(segs, shared, k, 1)
		if !lowest || !low {
			continue
		}
		dip := (before + after - 2*shared[k]) / 2
		changes[k] = clamp01((dip - topicNoise) / (topicClear - topicNoise))
		found = found || changes[k] > 0
	}
	if !found {
		return nil
	}
	return changes
}

// sharedWords is how much the words before each edge and after it have in
// common (the cosine of their counts, 0 to 1), or -1 where a side has too
// few words to say.
func sharedWords(segs []inventory.Segment, words, from []int, vocabulary int) []float64 {
	n := len(segs)
	shared := make([]float64, n+1)
	left, right := make([]int, vocabulary), make([]int, vocabulary)
	lo, hi := 0, 0
	for k := range shared {
		shared[k] = -1
		if k == 0 || k == n {
			continue
		}
		at := segs[k].StartSec
		for lo < k && segs[lo].StartSec < at-topicSide {
			lo++
		}
		for hi < n && (hi <= k || segs[hi].StartSec < at+topicSide) {
			hi++
		}
		before := words[max(from[lo], from[k]-topicMost):from[k]]
		after := words[from[k]:min(from[hi], from[k]+topicMost)]
		if len(before) < topicLeast || len(after) < topicLeast {
			continue
		}
		for _, id := range before {
			left[id]++
		}
		for _, id := range after {
			right[id]++
		}
		both, l, r := 0, 0, 0
		for _, id := range before {
			l += left[id]
			both += right[id]
		}
		for _, id := range after {
			r += right[id]
		}
		shared[k] = float64(both) / math.Sqrt(float64(l)*float64(r))
		for _, id := range before {
			left[id] = 0
		}
		for _, id := range after {
			right[id] = 0
		}
	}
	return shared
}

// topicPeak is the most shared words of an edge within topicSide seconds
// of edge k on one side of it (step -1 or 1), and whether no edge within
// topicNear seconds there shares fewer than edge k. Of edges that share
// the same, the first is the lowest.
func topicPeak(segs []inventory.Segment, shared []float64, k, step int) (peak float64, lowest bool) {
	peak = shared[k]
	for i, seen := k+step, 0; i > 0 && i < len(segs) && seen < topicGaps; i, seen = i+step, seen+1 {
		away := math.Abs(segs[i].StartSec - segs[k].StartSec)
		if away > topicSide || shared[i] < 0 {
			break
		}
		if away <= topicNear && (shared[i] < shared[k] || step < 0 && shared[i] == shared[k]) {
			return peak, false
		}
		peak = max(peak, shared[i])
	}
	return peak, true
}

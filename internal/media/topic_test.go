package media

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/trady/internal/inventory"
)

// Three topics of ten 5-second sentences each, so the topic changes at 50
// and at 100 seconds.
var topicTalks = map[string][]string{
	"en": {
		"So the bread starts with flour and water.", "You mix the flour until the dough is smooth.", "Then the dough rests in a warm bowl.",
		"The yeast makes the dough grow slowly.", "I bake the bread in a very hot oven.", "Some people put salt in the dough too late.",
		"The oven needs steam for a good crust.", "A wet dough gives the bread bigger holes.", "My first bread had a crust like stone.",
		"Now the flour is always from the same mill.",
		"We moved to the city for my job.", "The rent of our flat was too high.", "Our landlord raised the rent every year.",
		"A smaller flat was far from the office.", "The train to the office took an hour.", "I read a book on the train each day.",
		"The landlord never fixed the heating of the flat.", "In winter the flat was colder than the train.", "Then the office closed and the job was gone.",
		"We left the city and its rent behind.",
		"Running a marathon takes months of training.", "I ran three times a week before work.", "My knees hurt after every long run.",
		"The coach changed my shoes and my training.", "With new shoes the knees got better.", "A long run is slow, says the coach.",
		"Before the marathon you eat pasta and rest.", "The last miles of the marathon were awful.", "My coach waited at the finish with water.",
		"The training for the next marathon starts soon.",
	},
	"id": {
		"Jadi rotinya mulai dari tepung dan air.", "Tepung diaduk sampai adonannya halus.", "Terus adonan didiamkan di mangkuk hangat.",
		"Ragi bikin adonannya naik pelan-pelan.", "Aku panggang rotinya di oven yang panas.", "Banyak orang kasih garam ke adonan terlambat.",
		"Oven perlu uap supaya kulit roti renyah.", "Adonan basah bikin roti berongga besar.", "Roti pertamaku kulitnya keras seperti batu.",
		"Sekarang tepungnya selalu dari toko yang sama.",
		"Kami pindah ke Jakarta karena kerjaan.", "Sewa kontrakan kami mahal banget.", "Pemilik kontrakan menaikkan sewanya tiap tahun.",
		"Kontrakan yang murah jauh dari kantor.", "Naik kereta ke kantor itu satu jam.", "Aku baca buku di kereta setiap hari.",
		"Pemiliknya nggak pernah benerin atap kontrakan.", "Waktu hujan kontrakan bocor, kereta juga telat.", "Terus kantornya tutup dan kerjaan hilang.",
		"Kami tinggalkan Jakarta dan sewanya.",
		"Lari maraton itu butuh latihan berbulan-bulan.", "Aku lari tiga kali seminggu sebelum subuh.", "Lututku sakit setelah lari jauh.",
		"Pelatih mengganti sepatu dan latihan aku.", "Pakai sepatu baru, lututnya membaik.", "Lari jauh itu pelan, kata pelatih.",
		"Sebelum maraton makan nasi dan istirahat.", "Kilometer terakhir maraton itu berat.", "Pelatihku menunggu di garis akhir maraton.",
		"Latihan buat maraton berikutnya segera mulai.",
	},
}

// The topic changes where the words change, and nowhere near as much
// elsewhere, in English and in Indonesian.
func TestTopicChanges(t *testing.T) {
	for lang, lines := range topicTalks {
		got := TopicChanges(talk(lines...))
		if len(got) != len(lines)+1 {
			t.Fatalf("%s: %d edges for %d segments", lang, len(got), len(lines))
		}
		for k, v := range got {
			change := k == 10 || k == 20
			if change && v < 0.5 || !change && v > 0 {
				t.Errorf("%s: edge %d (%d s): %.2f; want a change at 50 and 100 s only", lang, k, k*5, v)
			}
		}
	}
}

// A talk with no change, one too short to say, and one of only words that
// every topic uses have no topic change.
func TestTopicChangesFindsNone(t *testing.T) {
	var same, common []string
	for range 40 {
		same = append(same, "We talked about the weather a bit.")
		common = append(common, "And then it was what it was, ya jadi begitu.")
	}
	for name, lines := range map[string][]string{"one topic": same, "common words": common, "short": topicTalks["en"][9:12], "empty": nil} {
		if got := TopicChanges(talk(lines...)); got != nil {
			t.Errorf("%s: %v, want none", name, got)
		}
	}
}

func TestTopicWord(t *testing.T) {
	for in, want := range map[string]string{"Rotinya,": "roti", "roti": "roti", "ovens.": "oven", "Oven": "oven", "landlord’s": "landlord", "bus": "bus",
		"The": "", "itulah": "", "Bagaimana?": "", "-": "", "a": "", "x": "", "It’s": "", "2026": "2026"} {
		if got := topicWord(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// With the topic signal a moment starts and ends where the topic does,
// and says what its edges added; the same talk without it does not.
func TestScoreMomentsOnTopicEdges(t *testing.T) {
	for lang, lines := range topicTalks {
		segs := talk(lines...)
		sig := Signals{Parts: map[Signal][]float64{}, Topics: TopicChanges(segs)}
		ms := ScoreMoments("p", segs, lang, 1, nil, sig)
		if len(ms) != 1 || ms[0].StartSec != 50 || ms[0].EndSec != 100 {
			t.Fatalf("%s: %+v; want the topic from 50 to 100 s", lang, ms)
		}
		topic, ok := signalOf(ms[0], SignalTopic)
		if !ok || topic.Part == nil || *topic.Part < 0.5 || *topic.Part > 1 || topic.Points < 15 || topic.Points > 30 {
			t.Errorf("%s: signals %+v; want the topic with its part and points", lang, ms[0].Signals)
		}
		if plain := ScoreMoments("p", segs, lang, 1, nil, Signals{}); plain[0].StartSec == 50 && plain[0].EndSec == 100 {
			t.Errorf("%s: the words alone give 50 to 100 s too, so this test shows nothing", lang)
		}
	}
}

// One edge on a change adds half of the points.
func TestTopicPart(t *testing.T) {
	sig := Signals{Topics: []float64{0, 1, 0, 0.5, 0}}
	for _, c := range []struct {
		i, j         int
		part, points float64
	}{{0, 0, 0.5, 15}, {1, 2, 0.75, 22.5}, {2, 3, 0, 0}, {3, 3, 0.25, 7.5}} {
		if part, points := sig.topicPart(c.i, c.j); part != c.part || points != c.points {
			t.Errorf("%d to %d: part %v, %v points; want %v, %v", c.i, c.j, part, points, c.part, c.points)
		}
	}
	if part, points := (Signals{}).topicPart(3, 7); part != 0 || points != 0 {
		t.Errorf("without the signal: %v, %v", part, points)
	}
}

// The most cues a subtitle file may hold, all at one time, and words no
// two cues share: the work stays bounded for each edge.
func TestTopicChangesOnManyCues(t *testing.T) {
	segs := make([]inventory.Segment, maxCues)
	for i := range segs {
		segs[i] = inventory.Segment{StartSec: 1, EndSec: 2, Text: fmt.Sprintf("word%d again%d", i, i/3)}
	}
	began := time.Now()
	TopicChanges(segs)
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("%d cues took %v", len(segs), took)
	}
}

// commonWords holds no word twice and none that topicWord cannot meet.
func TestCommonWordsAreLowerCase(t *testing.T) {
	for w := range commonWords {
		if w != strings.ToLower(w) || w != strings.TrimFunc(w, notLetter) {
			t.Errorf("%q is never met: a word is compared in lower case, without punctuation around it", w)
		}
	}
}

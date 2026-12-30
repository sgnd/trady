package media

import (
	"errors"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

func TestParseSignals(t *testing.T) {
	cases := []struct {
		in   string
		want []Signal
		bad  bool
	}{
		{in: "words", want: []Signal{SignalWords}},
		{in: "scene,loudness,words", want: []Signal{SignalWords, SignalLoudness, SignalScene}},
		{in: "words, chat", want: []Signal{SignalWords, SignalChat}},
		{in: "loudness,loudness", want: []Signal{SignalLoudness}},
		{in: "", bad: true},
		{in: "words,,scene", bad: true},
		{in: "Words", bad: true},
		{in: "volume", bad: true},
		{in: ",", bad: true},
	}
	for _, c := range cases {
		got, err := ParseSignals(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("%q: got %v, want an error", c.in, got)
			}
			continue
		}
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%q: got %v, %v; want %v", c.in, got, err, c.want)
		}
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func nearAll(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !near(a[i], b[i]) {
			return false
		}
	}
	return true
}

// A second is as loud as the recording usually is (the median of its
// seconds above -70 LUFS) up to 3 LU over it scores 0, and 12 LU over it
// scores 1; silence says nothing.
func TestLoudnessParts(t *testing.T) {
	got := loudnessParts([]float64{-30, -30, -30, -30, -18, -24, -120.7, math.Inf(-1)})
	want := []float64{0, 0, 0, 0, 1, 1.0 / 3, 0, 0}
	if !nearAll(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := loudnessParts([]float64{-120.7, -90, math.Inf(-1)}); got != nil {
		t.Errorf("silence only: got %v, want nil", got)
	}
	if got := loudnessParts(nil); got != nil {
		t.Errorf("nothing: got %v, want nil", got)
	}
}

// Chat counts the messages of the 10 seconds around each second (5 before
// it, 4 after), and a spike is how far that rises over the median of the
// recording, as a share of twice the median (at least 5 messages).
func TestChatParts(t *testing.T) {
	counts := make([]float64, 60)
	for i := range counts {
		counts[i] = 1
	}
	counts[30], counts[31], counts[32] = 10, 10, 10
	got := ChatParts(counts)
	if !near(got[31], 1) || !near(got[20], 0) || !near(got[0], 0) {
		t.Errorf("busy chat: parts at 0, 20, 31: %v %v %v; want 0, 0, 1", got[0], got[20], got[31])
	}
	// 35 is 5 after the spike: its window 30..39 holds the spike,
	// 3x10 + 7x1 = 37; the median is 10, so (37-10)/20 > 1
	if !near(got[35], 1) || !near(got[36], (28.0-10)/20) {
		t.Errorf("after the spike: 35 %v, 36 %v", got[35], got[36])
	}
	quiet := make([]float64, 30)
	quiet[10] = 3
	got = ChatParts(quiet)
	if !near(got[10], 0.6) || !near(got[15], 0.6) || !near(got[16], 0) || !near(got[5], 0) || !near(got[6], 0.6) {
		t.Errorf("quiet chat: got %v", got)
	}
	if got := ChatParts(make([]float64, 10)); got != nil {
		t.Errorf("no messages: got %v, want nil", got)
	}
}

// A scene score of 10 (scdet's threshold) or less is no change, 40 or more
// is a full one.
func TestSceneParts(t *testing.T) {
	got := sceneParts([]float64{0, 5, 33, 10, 70, 25})
	want := []float64{0, 0, 23.0 / 30, 0, 1, 0.5}
	if !nearAll(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestWindowPart(t *testing.T) {
	parts := []float64{0, 0.2, 0.9, 0.1}
	cases := []struct {
		start, end, want float64
	}{
		{0.5, 1.5, 0.2},
		{1.2, 2.1, 0.9},
		{3, 9, 0.1},
		{5, 9, 0},
		{0, 1, 0},
	}
	for _, c := range cases {
		if got := windowPart(parts, c.start, c.end); !near(got, c.want) {
			t.Errorf("%v to %v: got %v, want %v", c.start, c.end, got, c.want)
		}
	}
}

func TestFFmpegArgsOfSignals(t *testing.T) {
	want := []string{"-hide_banner", "-nostats", "-protocol_whitelist", "file", "-i", "/r/a b.mp4", "-vn", "-sn", "-dn", "-af", "ebur128", "-f", "null", "-"}
	if got := loudnessArgs("/r/a b.mp4"); !slices.Equal(got, want) {
		t.Errorf("loudness: got %q\nwant %q", got, want)
	}
	want = []string{"-hide_banner", "-nostats", "-protocol_whitelist", "file", "-i", "/r/a b.mp4", "-an", "-sn", "-dn", "-vf", "scdet=threshold=0", "-f", "null", "-"}
	if got := sceneArgs("/r/a b.mp4"); !slices.Equal(got, want) {
		t.Errorf("scene: got %q\nwant %q", got, want)
	}
}

// Only ebur128's own lines count, under either name ffmpeg logs a filter
// by: a tag of the recording that ffmpeg prints with the same words does
// not.
func TestParseLoudness(t *testing.T) {
	stderr := strings.Join([]string{
		"    comment         : t: 1.5 M: 0.0",
		"[Parsed_ebur128_0 @ 0x1] t: 0.0999773  TARGET:-23 LUFS    M:-120.7 S:-120.7     I: -70.0 LUFS       LRA:   0.0 LU",
		"[Parsed_ebur128_0 @ 0x1] t: 0.499977   TARGET:-23 LUFS    M: -21.8 S:-120.7     I: -21.8 LUFS       LRA:   0.0 LU",
		"[Parsed_ebur128_0 @ 0x1] t: 0.899977   TARGET:-23 LUFS    M: -25.0 S:-120.7     I: -21.8 LUFS       LRA:   0.0 LU",
		"[ebur128 @ 0x2] t: 2.1        TARGET:-23 LUFS    M: -30.5 S:-120.7     I: -21.8 LUFS       LRA:   0.0 LU",
		"[Parsed_ebur128_0 @ 0x1] t: 2.2        TARGET:-23 LUFS    M: nan S:-120.7",
		"[Parsed_ebur128_0 @ 0x1] t: -4         TARGET:-23 LUFS    M: -10 S:-120.7",
		"[Parsed_ebur128_0 @ 0x1] t: 900000     TARGET:-23 LUFS    M: -10 S:-120.7",
		"[Parsed_ebur128_0 @ 0x1] Summary:",
		"[Parsed_ebur128_0 @ 0x1] t: 3.3        TARGET:-23 LUFS    M:",
	}, "\n")
	got := parseLoudness(strings.NewReader(stderr))
	want := []float64{-21.8, math.Inf(-1), -30.5}
	if len(got) != len(want) || got[0] != want[0] || !math.IsInf(got[1], -1) || got[2] != want[2] {
		t.Errorf("got %v, want %v", got, want)
	}
}

// scdet's lines count as ffmpeg 9 names the filter ([Parsed_scdet_0 @])
// and as ffmpeg 6.1 to 8 do ([scdet @], scdet logging with its own
// context); a tag line does not.
func TestParseScenes(t *testing.T) {
	stderr := strings.Join([]string{
		"    title           : lavfi.scd.score: 99, lavfi.scd.time: 1",
		"[scdet @ 0x5633f965e100] lavfi.scd.score: 0.000, lavfi.scd.time: 0",
		"[scdet @ 0x5633f965e100] lavfi.scd.score: 33.048, lavfi.scd.time: 3",
		"[Parsed_scdet_0 @ 0x1] lavfi.scd.score: 12.5, lavfi.scd.time: 3.52",
		"[Parsed_scdet_0 @ 0x1] lavfi.scd.score: 150, lavfi.scd.time: 4",
		"[Parsed_scdet_0 @ 0x1] lavfi.scd.score: 20, lavfi.scd.time: -1",
		"[Parsed_scdet_0 @ 0x1] lavfi.scd.score: 20",
		"[Parsed_scdet_0 @ 0x1] lavfi.scd.score: 41, lavfi.scd.time: 5.04",
	}, "\n")
	got := parseScenes(strings.NewReader(stderr))
	want := []float64{0, 0, 0, 33.048, 0, 41}
	if !nearAll(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// flatTalk is a transcript of the same dull sentence every 5 seconds, so
// every window scores the same on its words.
func flatTalk(seconds int) []inventory.Segment {
	var lines []string
	for i := 0; i < seconds/5; i++ {
		lines = append(lines, "We talked about the weather a bit.")
	}
	return talk(lines...)
}

func spike(n int, at ...int) []float64 {
	parts := make([]float64, n)
	for _, a := range at {
		parts[a] = 1
	}
	return parts
}

func signalOf(m inventory.Moment, s Signal) (inventory.MomentSignal, bool) {
	for _, ms := range m.Signals {
		if ms.Signal == string(s) {
			return ms, true
		}
	}
	return inventory.MomentSignal{}, false
}

// On words that all score the same, a signal decides which window wins,
// and the moment says what each signal added.
func TestScoreMomentsWithSignals(t *testing.T) {
	segs := flatTalk(300)
	for _, s := range []Signal{SignalLoudness, SignalChat, SignalScene} {
		sig := Signals{Parts: map[Signal][]float64{s: spike(300, 201)}}
		ms := ScoreMoments("p", segs, "", 1, nil, sig)
		if len(ms) != 1 {
			t.Fatalf("%s: got %d moments", s, len(ms))
		}
		m := ms[0]
		if m.StartSec >= 202 || m.EndSec <= 201 {
			t.Errorf("%s: moment %v to %v misses the peak at 201", s, m.StartSec, m.EndSec)
		}
		part, ok := signalOf(m, s)
		if !ok || part.Part == nil || *part.Part != 1 || part.Points != signalWeight[s] {
			t.Errorf("%s: signals %+v; want part 1 and %v points", s, m.Signals, signalWeight[s])
		}
		words, ok := signalOf(m, SignalWords)
		if !ok || words.Part != nil || words.Points <= 0 {
			t.Errorf("%s: words %+v; want points and no part", s, words)
		}
		if want := 40 + words.Points + signalWeight[s]; math.Abs(float64(m.Score)-want) > 1 {
			t.Errorf("%s: score %d, want about %v", s, m.Score, want)
		}
	}
}

// Without the words, each window starts from the 40 of a window with
// nothing in it, and the words are not named.
func TestScoreMomentsWithoutWords(t *testing.T) {
	sig := Signals{NoWords: true, Parts: map[Signal][]float64{SignalLoudness: spike(300, 120)}}
	ms := ScoreMoments("p", flatTalk(300), "", 1, nil, sig)
	if len(ms) != 1 || ms[0].Score != 55 || ms[0].StartSec >= 121 || ms[0].EndSec <= 120 {
		t.Fatalf("got %+v; want one moment over 120 s that scores 40 + 15", ms)
	}
	if _, ok := signalOf(ms[0], SignalWords); ok || len(ms[0].Signals) != 1 {
		t.Errorf("signals %+v; want loudness only", ms[0].Signals)
	}
}

// A signal that was read but is quiet in the moment is named with part 0.
func TestScoreMomentsNamesAQuietSignal(t *testing.T) {
	sig := Signals{Parts: map[Signal][]float64{SignalScene: make([]float64, 300)}}
	ms := ScoreMoments("p", flatTalk(300), "", 1, nil, sig)
	part, ok := signalOf(ms[0], SignalScene)
	if !ok || part.Part == nil || *part.Part != 0 || part.Points != 0 {
		t.Errorf("signals %+v; want scene with part 0", ms[0].Signals)
	}
}

// Without a transcript, the moments sit on the peaks of the signals: 30
// seconds from 20 before the peak, inside the recording, strongest first,
// not overlapping, and none where every signal is 0.
func TestPeakMoments(t *testing.T) {
	loud := spike(600, 200, 5)
	loud[5] = 0.4
	loud[595] = 0.5
	sig := Signals{Parts: map[Signal][]float64{SignalLoudness: loud, SignalScene: spike(600, 205)}}
	ms := PeakMoments("p", sig, 600, 5)
	want := []struct {
		start, end float64
		category   string
	}{{0, 30, "loudness"}, {180, 210, "loudness"}, {570, 600, "loudness"}}
	if len(ms) != len(want) {
		t.Fatalf("got %+v, want %d moments", ms, len(want))
	}
	for i, w := range want {
		m := ms[i]
		if m.StartSec != w.start || m.EndSec != w.end || m.Category != w.category || m.SourceID != "p" {
			t.Errorf("moment %d: %+v; want %v to %v, %s", i, m, w.start, w.end, w.category)
		}
	}
	if ms[1].Title != "Moment at 3:20" || ms[1].Score != 65 {
		t.Errorf("moment at 200: title %q, score %d; want Moment at 3:20 and 40 + 15 + 10", ms[1].Title, ms[1].Score)
	}
	if got := PeakMoments("p", sig, 600, 1); len(got) != 1 || got[0].StartSec != 180 {
		t.Errorf("most 1: got %+v", got)
	}
	if got := PeakMoments("p", Signals{Parts: map[Signal][]float64{SignalChat: make([]float64, 600)}}, 600, 3); len(got) != 0 {
		t.Errorf("quiet signals: got %+v, want none", got)
	}
	if got := PeakMoments("p", Signals{Parts: map[Signal][]float64{SignalChat: spike(10, 3)}}, 10, 3); len(got) != 0 {
		t.Errorf("10 s recording: got %+v, want none", got)
	}
}

// A chat spike at 0:50 to 0:52 of a 60 s recording makes a flat top of
// parts (the 10 s sum is clamped to 1 from 0:46 to 0:57): the moment is
// named after the middle of that top, not its first second, and its
// window starts 20 s before it, kept inside the recording.
func TestPeakMomentsTakeTheMiddleOfAFlatTop(t *testing.T) {
	counts := make([]float64, 60)
	counts[50], counts[51], counts[52] = 10, 10, 10
	ms := PeakMoments("p", Signals{Parts: map[Signal][]float64{SignalChat: ChatParts(counts)}}, 60, 1)
	if len(ms) != 1 || ms[0].Title != "Moment at 0:51" || ms[0].StartSec != 30 || ms[0].EndSec != 60 {
		t.Fatalf("got %+v; want Moment at 0:51, 30 to 60", ms)
	}
	counts = make([]float64, 600)
	counts[300], counts[301], counts[302] = 10, 10, 10
	ms = PeakMoments("p", Signals{Parts: map[Signal][]float64{SignalChat: ChatParts(counts)}}, 600, 1)
	if len(ms) != 1 || ms[0].Title != "Moment at 5:01" || ms[0].StartSec != 281 {
		t.Errorf("got %+v; want Moment at 5:01 from 281", ms)
	}
}

// A peak without a tie keeps its own second.
func TestPeakMomentsKeepASinglePeak(t *testing.T) {
	loud := spike(100, 50)
	loud[49], loud[51] = 0.5, 0.5
	ms := PeakMoments("p", Signals{Parts: map[Signal][]float64{SignalLoudness: loud}}, 100, 1)
	if len(ms) != 1 || ms[0].Title != "Moment at 0:50" || ms[0].StartSec != 30 {
		t.Errorf("got %+v; want Moment at 0:50 from 30", ms)
	}
}

// The chat category wins where chat adds the most points.
func TestPeakMomentsCategoryIsTheStrongestSignal(t *testing.T) {
	loud := make([]float64, 100)
	loud[50] = 1
	chat := make([]float64, 100)
	chat[50] = 0.9
	ms := PeakMoments("p", Signals{Parts: map[Signal][]float64{SignalLoudness: loud, SignalChat: chat}}, 100, 1)
	if len(ms) != 1 || ms[0].Category != "chat" {
		t.Errorf("got %+v; want chat (18 points) over loudness (15)", ms)
	}
}

func TestParseChatYtDlp(t *testing.T) {
	line := func(offset string, action string) string {
		return `{"replayChatItemAction": {"actions": [{"clickTrackingParams": "x", "` + action +
			`": {"item": {"liveChatTextMessageRenderer": {"message": {"runs": [{"text": "hi"}]}, "authorName": {"simpleText": "Alice"}}}}}], "videoOffsetTimeMsec": ` + offset + `}}`
	}
	file := "\ufeff" + strings.Join([]string{
		line(`"1500"`, "addChatItemAction"),
		line(`1700`, "addChatItemAction"),
		line(`"2500"`, "addLiveChatTickerItemAction"),
		line(`"-3000"`, "addChatItemAction"),
		"{not json",
		"",
		line(`"3600000"`, "addChatItemAction"),
	}, "\n")
	got, err := parseChat(strings.NewReader(file), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if got.Format != ChatYtDlp || got.Messages != 3 || got.Skipped != 2 || len(got.PerSecond) != 3601 || got.PerSecond[1] != 2 || got.PerSecond[3600] != 1 {
		t.Errorf("got format %q, %d messages, %d skipped, %d seconds, at 1 %v", got.Format, got.Messages, got.Skipped, len(got.PerSecond), got.PerSecond[1])
	}
}

// yt-dlp saves a chat it reads while the stream is live with the time on
// the line, beside the action, and "None" before it knows the time.
func TestParseChatYtDlpSavedLive(t *testing.T) {
	line := func(offset string) string {
		return `{"replayChatItemAction": {"actions": [{"addChatItemAction": {"item": {"liveChatTextMessageRenderer": {"authorName": {"simpleText": "Bob"}}}}}]}, "videoOffsetTimeMsec": ` + offset + `, "isLive": true}`
	}
	file := strings.Join([]string{line(`"None"`), line(`"2100"`), line(`"2900"`), line(`"65000"`)}, "\n")
	got, err := parseChat(strings.NewReader(file), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if got.Format != ChatYtDlp || got.Messages != 3 || got.Skipped != 1 || got.PerSecond[2] != 2 || got.PerSecond[65] != 1 {
		t.Errorf("got format %q, %d messages, %d skipped, %v", got.Format, got.Messages, got.Skipped, got.PerSecond)
	}
}

func TestParseChatText(t *testing.T) {
	file := strings.Join([]string{
		"# exported chat",
		"1.5\thello",
		"",
		"00:02\thi there",
		"[0:00:03] bob: yo",
		"1:02:03\tlate",
		"7",
		"abc\tbad",
		"1:61\tbad seconds",
		"-3\tnegative",
		"NaN\tnot a number",
		"1e3\tno exponents",
		"999999999\ttoo late",
		"2.5.1\ttwo dots",
	}, "\r\n")
	got, err := parseChat(strings.NewReader(file), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if got.Format != ChatText || got.Messages != 5 || got.Skipped != 7 {
		t.Fatalf("got format %q, %d messages, %d skipped; want text, 5, 7", got.Format, got.Messages, got.Skipped)
	}
	for sec, n := range map[int]float64{1: 1, 2: 1, 3: 1, 7: 1, 3723: 1} {
		if got.PerSecond[sec] != n {
			t.Errorf("second %d: %v, want %v", sec, got.PerSecond[sec], n)
		}
	}
}

func TestParseChatRefusesWhatItCannotRead(t *testing.T) {
	for name, file := range map[string]string{
		"plain text":         "hello world\nfoo bar\n",
		"json of something":  `{"a": 1}` + "\n" + `{"b": 2}`,
		"only a broken json": "{oops",
	} {
		if _, err := parseChat(strings.NewReader(file), 1<<20); !errors.Is(err, ErrChatUnknown) {
			t.Errorf("%s: err %v, want ErrChatUnknown", name, err)
		}
	}
	got, err := parseChat(strings.NewReader("\n\n# nothing yet\n"), 1<<20)
	if err != nil || got.Messages != 0 {
		t.Errorf("empty: %+v, %v; want no messages and no error", got, err)
	}
	if _, err := parseChat(strings.NewReader(strings.Repeat("1\tx\n", 100)), 99); !errors.Is(err, ErrChatTooLarge) {
		t.Errorf("over the size limit: err %v, want ErrChatTooLarge", err)
	}
}

// A line longer than 1 MiB is skipped whole; the lines around it count.
func TestParseChatSkipsAHugeLine(t *testing.T) {
	file := "1\ta\n" + "2\t" + strings.Repeat("x", 3<<20) + "\n3\tc\n"
	got, err := parseChat(strings.NewReader(file), 1<<30)
	if err != nil || got.Messages != 2 || got.Skipped != 1 || got.PerSecond[3] != 1 {
		t.Errorf("got %d messages, %d skipped, %v", got.Messages, got.Skipped, err)
	}
}

func FuzzParseChat(f *testing.F) {
	f.Add("1.5\thello\n00:02\thi\n")
	f.Add(`{"replayChatItemAction": {"actions": [{"addChatItemAction": {}}], "videoOffsetTimeMsec": "1500"}}`)
	f.Add("[1:00:00] x\n{\n")
	f.Fuzz(func(t *testing.T, s string) {
		got, err := parseChat(strings.NewReader(s), 1<<16)
		if err != nil {
			return
		}
		sum := 0.0
		for _, n := range got.PerSecond {
			sum += n
		}
		if int(sum) != got.Messages || len(got.PerSecond) > maxSignalSeconds {
			t.Errorf("%d messages, but the seconds hold %v; %d seconds", got.Messages, sum, len(got.PerSecond))
		}
	})
}

// A peak near the end of a recording that is not a whole number of seconds
// long ends where the recording ends.
func TestPeakMomentsEndWithTheRecording(t *testing.T) {
	ms := PeakMoments("p", Signals{Parts: map[Signal][]float64{SignalLoudness: spike(600, 595)}}, 599.5, 1)
	if len(ms) != 1 || ms[0].StartSec != 569.5 || ms[0].EndSec != 599.5 {
		t.Errorf("got %+v; want 569.5 to 599.5", ms)
	}
}

// A peak after the recording's known end makes no moment.
func TestPeakMomentsIgnoreAPeakPastTheEnd(t *testing.T) {
	sig := Signals{Parts: map[Signal][]float64{SignalLoudness: spike(600, 500)}}
	if got := PeakMoments("p", sig, 100, 3); len(got) != 0 {
		t.Errorf("peak at 500 s of a 100 s recording: got %+v, want none", got)
	}
}

func TestSignalSeconds(t *testing.T) {
	for _, c := range []struct {
		in   float64
		want int
	}{{0, 0}, {-5, 0}, {math.NaN(), 0}, {math.Inf(1), 0}, {14.2, 15}, {599.5, 600}, {600, 600}, {1e12, maxSignalSeconds}} {
		if got := SignalSeconds(c.in); got != c.want {
			t.Errorf("%v: got %d, want %d", c.in, got, c.want)
		}
	}
}

// allocated is how many bytes fn allocates.
func allocated(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// A recording that claims to be very long costs no more than its signals:
// without a signal nothing is allocated for its length, and with one the
// seconds looked at are the signal's own.
func TestPeakMomentsStaySmallForAHugeDuration(t *testing.T) {
	var none, one []inventory.Moment
	if n := allocated(func() { none = PeakMoments("p", Signals{}, 1e12, 5) }); none != nil || n > 1<<20 {
		t.Errorf("no signal: %+v, %d bytes; want nil and almost nothing", none, n)
	}
	sig := Signals{Parts: map[Signal][]float64{SignalLoudness: spike(600, 200)}}
	if n := allocated(func() { one = PeakMoments("p", sig, 1e8, 5) }); len(one) != 1 || one[0].StartSec != 180 || n > 1<<20 {
		t.Errorf("1e8 s: %+v, %d bytes; want one moment at 180 and under 1 MiB", one, n)
	}
	if got := PeakMoments("p", sig, math.NaN(), 5); len(got) != 1 || got[0].EndSec != 210 {
		t.Errorf("a length that is not a number: %+v; want the moment at 180 to 210", got)
	}
}

// A flat top is a run of equal sums; its middle second is the pick,
// also when the run touches either end of the recording.
func TestFlatTopMiddle(t *testing.T) {
	cases := []struct {
		name string
		sum  []float64
		at   int
		want int
	}{
		{"no tie", []float64{1, 3, 2}, 1, 1},
		{"tie to the left", []float64{1, 3, 3, 3, 2}, 3, 2},
		{"tie to the right", []float64{1, 3, 3, 3, 2}, 1, 2},
		{"run from the first second", []float64{3, 3, 3, 1}, 2, 1},
		{"run to the last second", []float64{1, 3, 3, 3}, 1, 2},
		{"all equal", []float64{2, 2, 2, 2, 2}, 0, 2},
	}
	for _, c := range cases {
		if got := flatTopMiddle(c.sum, c.at); got != c.want {
			t.Errorf("%s: flatTopMiddle(%v, %d) = %d, want %d", c.name, c.sum, c.at, got, c.want)
		}
	}
}

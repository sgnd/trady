package media

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os/exec"
	"slices"
	"strings"

	"github.com/sgnd/trady/internal/store"
)

// soundLate is how many seconds later than it should the sound of a part
// may begin before Cut reads it another way. It is longer than a packet of
// sound, so an ordinary recording never gets there.
const soundLate = 0.2

// soundLost says whether the seek to the start of one of parts skips sound
// that src has there. ffmpeg seeks to a frame of the picture and reads
// everything from that place in the file on. When the first frame comes
// late, or a frame is stored after the sound of its time (a picture with a
// frame every few seconds, in Matroska), the sound before that place is
// gone, and the clip plays without it. Only packets are read, none decoded.
func soundLost(ctx context.Context, ffmpeg, src string, parts []Span) bool {
	for _, p := range parts {
		sought := firstSound(ctx, ffmpeg, src, p, true)
		// the sound may begin late in the recording itself: a read without
		// a seek tells
		if sought > soundLate && firstSound(ctx, ffmpeg, src, p, false) < sought-soundLate {
			return true
		}
	}
	return false
}

// firstSound is how many seconds after the start of p the first packet of
// sound comes that ffmpeg reads from src, with a seek as Cut does or from
// the start of the file; infinity when it reads none.
func firstSound(ctx context.Context, ffmpeg, src string, p Span, seek bool) float64 {
	at := []string{"-ss", fmt.Sprintf("%.3f", p.Start)}
	args := []string{"-v", "error", "-nostdin"}
	if seek {
		args = append(append(args, at...), input(src)...)
	} else {
		args = append(append(args, input(src)...), at...)
	}
	args = append(args, "-t", fmt.Sprintf("%.3f", p.End-p.Start), "-vn", "-c:a", "copy", "-frames:a", "1", "-f", "framecrc", "-")
	cmd := exec.CommandContext(ctx, ffmpeg, args...) // #nosec G204 -- ffmpeg from PATH
	cmd.Env = store.ChildEnv()
	b, err := cmd.Output()
	if err != nil {
		return math.Inf(1)
	}
	return packetTime(b)
}

// packetTime is the time in seconds of the first packet in the framecrc
// output b ("#tb 0: 1/1000", then "0, dts, pts, ..."); infinity without one.
func packetTime(b []byte) float64 {
	var num, den, dts, pts float64
	for line := range bytes.Lines(b) {
		if _, err := fmt.Sscanf(string(line), "#tb 0: %g/%g", &num, &den); err == nil {
			continue
		}
		if _, err := fmt.Sscanf(string(line), "0, %g, %g,", &dts, &pts); err == nil && den > 0 {
			return pts * num / den
		}
	}
	return math.Inf(1)
}

// soundFromStart changes args, ffmpeg's arguments of Cut up to the
// encoders, so the sound of parts comes from one more input: src again,
// read from its start without a seek. The picture is read as before.
func soundFromStart(args []string, src string, parts []Span) []string {
	end := 0.0
	for _, p := range parts {
		end = max(end, p.End)
	}
	trim := func(p Span) string {
		return fmt.Sprintf("atrim=start=%.3f:end=%.3f,asetpts=PTS-%.3f/TB", p.Start, p.End, p.Start)
	}
	args = slices.Clone(args)
	if g := slices.Index(args, "-filter_complex"); g >= 0 {
		var pre strings.Builder
		graph := args[g+1]
		for i, p := range parts {
			fmt.Fprintf(&pre, "[%d:a]%s[whole%d];", len(parts), trim(p), i)
			graph = strings.ReplaceAll(graph, fmt.Sprintf("[%d:a]", i), fmt.Sprintf("[whole%d]", i))
		}
		args[g+1] = pre.String() + graph
	} else if a := slices.Index(args, "-af"); a >= 0 {
		args[a+1] = trim(parts[0]) + "," + args[a+1]
	} else {
		args = append(args, "-af", trim(parts[0]))
	}
	last := 0 // the last input's path
	for i, a := range args {
		if a == "-i" {
			last = i + 1
		}
	}
	again := append([]string{"-vn", "-t", fmt.Sprintf("%.3f", end)}, input(src)...)
	args = slices.Insert(args, last+1, again...)
	// without the first input's sound, ffmpeg takes that of the new one
	return slices.Insert(args, slices.Index(args, "-ss"), "-an")
}

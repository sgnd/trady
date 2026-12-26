package media

import "math"

// Frame is the picture a clip is cut to: the recording's own, or a
// vertical 9:16 one for phones. A vertical frame needs no model: crop
// keeps the middle of the picture, and blur keeps all of it over a
// blurred copy of itself.
type Frame string

const (
	FrameOriginal Frame = "original" // the recording's own size and shape
	FrameCrop     Frame = "crop"     // 1080x1920, filled from the middle; the sides are cut off
	FrameBlur     Frame = "blur"     // 1080x1920, the whole picture over a blurred copy of itself
)

// Frames are the frames `clip create --frame` takes, the default first.
var Frames = []Frame{FrameOriginal, FrameCrop, FrameBlur}

// The size of a vertical clip.
const (
	verticalWidth  = 1080
	verticalHeight = 1920
)

// verticalMarginPercent is how high word captions stand in a vertical
// frame, as a share of its height: clear of the buttons a phone app lays
// over the lower part, and in blur over the band under the picture.
const verticalMarginPercent = 25

// ParseFrame reads the value of --frame; "" is the recording's own frame.
func ParseFrame(s string) (Frame, bool) {
	if s == "" {
		return FrameOriginal, true
	}
	for _, f := range Frames {
		if string(f) == s {
			return f, true
		}
	}
	return "", false
}

// vertical says whether f is a 9:16 frame.
func (f Frame) vertical() bool { return f == FrameCrop || f == FrameBlur }

// Size is the size of a clip in frame f of a width x height recording
// (0 when unknown).
func (f Frame) Size(width, height int) (int, int) {
	if f.vertical() {
		return verticalWidth, verticalHeight
	}
	return width, height
}

// fill scales the picture until it covers the vertical frame, then cuts
// off what sticks out on both sides (or top and bottom) evenly.
const fill = "scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920"

// squarePixels makes the pixels square first: a recording stored with wide
// or narrow pixels (1440x1080 shown as 16:9) is scaled to the shape it is
// shown in, so the frame's own scale keeps that shape.
const squarePixels = "scale=iw*sar:ih,setsar=1,"

// Filter is the ffmpeg video filter that makes frame f, "" for the
// recording's own. The last setsar=1 keeps the pixels square, so players
// show 1080x1920 as 9:16.
func (f Frame) Filter() string {
	switch f {
	case FrameCrop:
		return squarePixels + fill + ",setsar=1"
	case FrameBlur:
		return squarePixels + "split[back][front];" +
			"[back]" + fill + ",boxblur=20:2[blurred];" +
			"[front]scale=1080:1920:force_original_aspect_ratio=decrease[sharp];" +
			"[blurred][sharp]overlay=(W-w)/2:(H-h)/2,setsar=1"
	}
	return ""
}

// lineCaptionStyle is the force_style of line captions (an .srt burned in
// with the subtitles filter). Its numbers are on libass's 288-line canvas:
// in a vertical frame the text is as big as word captions (about 6% of the
// width) and stands as high.
func (f Frame) lineCaptionStyle() string {
	if f.vertical() {
		return "FontSize=10,Outline=1,MarginV=72"
	}
	return "FontSize=18,Outline=2,MarginV=40"
}

// ForFrame is the style s as it stands in frame f: captions at the bottom
// stand, in a vertical frame, no lower than verticalMarginPercent above
// it. The size needs no change, since it is a share of the shorter side.
func (s Style) ForFrame(f Frame) Style {
	if f.vertical() && (s.Position == "bottom" || s.Position == "bottom-left") {
		s.MarginPercent = math.Max(s.MarginPercent, verticalMarginPercent)
	}
	return s
}

// headingMarginPercent is how far below the top the heading stands, as a
// share of the frame's height: in a vertical frame clear of the bar a
// phone app lays over the top, and in blur over the band above the picture.
func (f Frame) headingMarginPercent() float64 {
	if f.vertical() {
		return 12
	}
	return 6
}

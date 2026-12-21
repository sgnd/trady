package cli

import (
	"strings"
	"testing"
)

func TestNextStepsNameTheExactCommand(t *testing.T) {
	model := "/home/me/.trady/models/ggml-base.bin"
	cases := []struct {
		name  string
		goos  string
		have  tools
		wants []string // each must appear in some step's command, in this order of tools
		tools []string
	}{
		{"everything there", "darwin", tools{FFmpeg: true, FFprobe: true, Whisper: true, Model: true}, nil, nil},
		{"mac, nothing", "darwin", tools{}, []string{"brew install ffmpeg", "brew install whisper-cpp", "curl -fL --create-dirs -o " + model}, []string{"ffmpeg", "whisper-cli", "whisper model"}},
		{"linux, only the model", "linux", tools{FFmpeg: true, FFprobe: true, Whisper: true}, []string{"curl -fL --create-dirs -o " + model + " " + modelURL}, []string{"whisper model"}},
		{"linux, no whisper", "linux", tools{FFmpeg: true, FFprobe: true, Model: true}, []string{"cmake -B build"}, []string{"whisper-cli"}},
		{"linux, no ffmpeg", "linux", tools{Whisper: true, Model: true}, []string{"sudo apt install ffmpeg"}, []string{"ffmpeg"}},
		{"windows", "windows", tools{}, []string{"winget install Gyan.FFmpeg", "whisper-bin-x64.zip", "curl.exe -fL --create-dirs -o"}, []string{"ffmpeg", "whisper-cli", "whisper model"}},
		{"mac, ffmpeg without libass", "darwin", tools{FFmpeg: true, FFprobe: true, Whisper: true, Model: true, NoLibass: true}, []string{"ffmpeg -filters | grep ass"}, []string{"libass"}},
		{"linux, ffmpeg without libass", "linux", tools{FFmpeg: true, FFprobe: true, Whisper: true, Model: true, NoLibass: true}, []string{"sudo apt install ffmpeg"}, []string{"libass"}},
		{"ffprobe missing means ffmpeg install", "darwin", tools{FFmpeg: true, Whisper: true, Model: true}, []string{"brew install ffmpeg"}, []string{"ffprobe"}},
	}
	for _, c := range cases {
		steps := nextSteps(c.goos, model, c.have)
		if len(steps) != len(c.wants) {
			t.Errorf("%s: %d steps, want %d: %+v", c.name, len(steps), len(c.wants), steps)
			continue
		}
		for i, s := range steps {
			if !strings.Contains(s.Command, c.wants[i]) || s.Tool != c.tools[i] {
				t.Errorf("%s: step %d = %+v, want tool %q and command with %q", c.name, i, s, c.tools[i], c.wants[i])
			}
		}
	}
}

// On a fresh machine the models folder does not exist, so the download
// command makes it itself (curl --create-dirs) and needs no mkdir, which cmd
// and PowerShell spell differently. The Windows command is one line that cmd
// and PowerShell both run: curl.exe, not the PowerShell alias, and a quoted
// path.
func TestModelHintCreatesItsFolder(t *testing.T) {
	cases := []struct{ goos, path, want string }{
		{"darwin", "/Users/me/.trady/models/ggml-base.bin", "curl -fL --create-dirs -o /Users/me/.trady/models/ggml-base.bin " + modelURL},
		{"linux", "/home/me/my files/.trady/models/ggml-base.bin", `curl -fL --create-dirs -o "/home/me/my files/.trady/models/ggml-base.bin" ` + modelURL},
		{"windows", `C:\Users\me\.trady\models\ggml-base.bin`, `curl.exe -fL --create-dirs -o "C:\Users\me\.trady\models\ggml-base.bin" ` + modelURL},
	}
	for _, c := range cases {
		steps := nextSteps(c.goos, c.path, tools{FFmpeg: true, FFprobe: true, Whisper: true})
		if len(steps) != 1 || steps[0].Command != c.want {
			t.Errorf("%s: %+v, want the one command %q", c.goos, steps, c.want)
		}
	}
}

func TestDoctorTextShowsNextCommands(t *testing.T) {
	d := doctorData{Home: "h", Network: "none", OK: true, Next: []nextStep{{Tool: "ffmpeg", Command: "brew install ffmpeg"}}}
	got := d.Text()
	if !strings.Contains(got, "next: brew install ffmpeg") || !strings.Contains(got, "ffmpeg") {
		t.Errorf("text lacks the next command:\n%s", got)
	}
}

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"/home/me/.trady/models/m.bin": "/home/me/.trady/models/m.bin",
		"/home/me/my models/m.bin":     `"/home/me/my models/m.bin"`,
		`/tmp/a"b`:                     `"/tmp/a\"b"`,
		"/tmp/$HOME":                   `"/tmp/\$HOME"`,
		"/tmp/a`id`":                   "\"/tmp/a\\`id\\`\"",
		"ep\x1b[31m\x07":               `"ep\e[31m\x07"`,
	}
	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

// doctor names what a missing ass filter means.
func TestDoctorWarnsWithoutLibass(t *testing.T) {
	w := libassWarning(tools{FFmpeg: true, NoLibass: true})
	if !strings.Contains(w, ".srt") || !strings.Contains(w, "not burned") {
		t.Fatalf("warning %q", w)
	}
	if libassWarning(tools{FFmpeg: true}) != "" || libassWarning(tools{NoLibass: true}) != "" {
		t.Fatal("a warning without the condition")
	}
}

// The macOS hint names no tap or package that was not checked to have libass.
func TestLibassHintNamesNoUncheckedTap(t *testing.T) {
	for _, s := range nextSteps("darwin", "/m", tools{FFmpeg: true, FFprobe: true, Whisper: true, Model: true, NoLibass: true}) {
		if strings.Contains(s.Command, "brew") || strings.Contains(s.Command, "tap") {
			t.Fatalf("unchecked install hint: %q", s.Command)
		}
	}
}

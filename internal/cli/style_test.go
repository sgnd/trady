package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

func TestStyleListAndShow(t *testing.T) {
	withRecording(t, 600)
	code, env := trady(t, "style", "list")
	styles, _ := dataOf(env)["styles"].([]any)
	var names []string
	for _, s := range styles {
		m := s.(map[string]any)
		names = append(names, m["name"].(string))
		if m["built_in"] != true {
			t.Errorf("style list: %v is not built in", m)
		}
	}
	if code != 0 || !slices.Equal(names, []string{"highlight", "karaoke", "boxed", "lower-third", "minimal"}) {
		t.Fatalf("style list: exit %d, %v", code, env)
	}
	code, env = trady(t, "style", "show", "highlight")
	s, _ := dataOf(env)["style"].(map[string]any)
	h, _ := s["heading"].(map[string]any)
	if code != 0 || s["spoken"] != "#FFD400" || s["built_in"] != true || s["format"] != float64(1) || h["for_sec"] != float64(3) ||
		!strings.Contains(dataOf(env)["note"].(string), "word times") {
		t.Fatalf("style show: exit %d, %v", code, env)
	}
	code, env = trady(t, "style", "show", "neon")
	if c, _, _ := errorOf(env); code != out.ExitNotFound || c != codeStyleNotFound {
		t.Errorf("style show neon: exit %d, %v", code, env)
	}
	code, text, _ := tradyText(t, "style", "list")
	if code != 0 || !strings.Contains(text, "highlight") || !strings.Contains(text, "(default)") || !strings.Contains(text, "lower-third") {
		t.Errorf("style list text: exit %d, %q", code, text)
	}
}

// exportStyle writes the built-in style name to a new file and returns it.
func exportStyle(t *testing.T, name string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name+".json")
	code, env := trady(t, "style", "export", name, "--to", file)
	if code != 0 || dataOf(env)["file"] != file || dataOf(env)["style"] != name {
		t.Fatalf("style export %s: exit %d, %v", name, code, env)
	}
	return file
}

// `style export` writes a built-in style to a file that reads back as the
// same style; it never writes over a file, and --dry-run writes nothing.
func TestStyleExport(t *testing.T) {
	withRecording(t, 600)
	file := exportStyle(t, "karaoke")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := media.ParseStyle(b); err != nil || got.Name != "karaoke" || got.Highlight != "jump" {
		t.Errorf("exported file reads as %+v, %v", got, err)
	}
	code, env := trady(t, "style", "export", "karaoke", "--to", file)
	if c, _, _ := errorOf(env); code != out.ExitConflict || c != codeFileExists {
		t.Errorf("export over a file: exit %d, %v", code, env)
	}
	if after, _ := os.ReadFile(file); string(after) != string(b) {
		t.Error("export over a file changed it")
	}
	dry := filepath.Join(t.TempDir(), "dry.json")
	code, env = trady(t, "style", "export", "boxed", "--to", dry, "--dry-run")
	if _, err := os.Stat(dry); code != 0 || !os.IsNotExist(err) || dataOf(env)["file"] != dry {
		t.Errorf("--dry-run: exit %d, %v, stat %v", code, env, err)
	}
	for _, args := range [][]string{{"style", "export", "karaoke"}, {"style", "export", "--to", dry}} {
		if code, env := trady(t, args...); code != out.ExitUsage {
			t.Errorf("%v: exit %d, %v", args, code, env)
		}
	}
	code, env = trady(t, "style", "export", "neon", "--to", dry)
	if c, _, _ := errorOf(env); code != out.ExitNotFound || c != codeStyleNotFound {
		t.Errorf("export neon: exit %d, %v", code, env)
	}
}

// writeStyle writes body to a new style file and returns its path.
func writeStyle(t *testing.T, body string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "mine.json")
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// A person's style file: `style show FILE` reads it, and a broken one stops
// with STYLE_INVALID (exit 2), a missing one with FILE_NOT_FOUND (exit 3).
func TestStyleShowFile(t *testing.T) {
	withRecording(t, 600)
	file := exportStyle(t, "boxed")
	code, env := trady(t, "style", "show", file)
	s, _ := dataOf(env)["style"].(map[string]any)
	if code != 0 || s["name"] != "boxed" || s["built_in"] != false || s["file"] != file {
		t.Fatalf("style show FILE: exit %d, %v", code, env)
	}
	bad := writeStyle(t, strings.Replace(string(media.DefaultStyle.JSON()), `"font": "Arial"`, `"font": "Arial,0,{\\an8}"`, 1))
	code, env = trady(t, "style", "show", bad)
	if c, msg, _ := errorOf(env); code != out.ExitUsage || c != codeStyleInvalid || !strings.Contains(msg, "font") {
		t.Errorf("broken file: exit %d, %v", code, env)
	}
	code, env = trady(t, "style", "show", filepath.Join(t.TempDir(), "none.json"))
	if c, _, _ := errorOf(env); code != out.ExitNotFound || c != codeFileNotFound {
		t.Errorf("missing file: exit %d, %v", code, env)
	}
}

// withWords saves a transcript with word times over the picked window of
// ep1 (10 to 40 s).
func withWords(t *testing.T, src inventory.Source) {
	t.Helper()
	segs := []inventory.Segment{{StartSec: 10, EndSec: 14, Text: "Hello there friend", Words: []inventory.Word{
		{Text: "Hello", StartSec: 10, EndSec: 11}, {Text: "there", StartSec: 11, EndSec: 12}, {Text: "friend.", StartSec: 12, EndSec: 14}}}}
	if _, err := inventory.SaveTranscript(t.Context(), src.ID, "test", "", segs); err != nil {
		t.Fatal(err)
	}
}

// styleLineOf is the Style line of the captions file the stand-in ffmpeg
// was given.
func styleLineOf(t *testing.T, rec, file string) string {
	t.Helper()
	b, err := os.ReadFile(rec + file)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "Style: ") {
			return l
		}
	}
	return ""
}

// clip create without --style draws the default captions as Trady always
// did: the same Style line, and the result and sidecar name highlight and
// no style file.
func TestClipCreateDefaultStyleUnchanged(t *testing.T) {
	_, src := withVideo(t)
	fakeFFmpegWithLibass(t)
	withWords(t, src)
	rec := recordArgs(t)
	to := filepath.Join(t.TempDir(), "out")
	code, env := trady(t, "clip", "create", "ep1", "--to", to)
	if code != 0 || resultOf(env)["style"] != "highlight" || resultOf(env)["style_file"] != nil {
		t.Fatalf("exit %d, %v", code, env)
	}
	want := "Style: Default,Arial,65,&H0000D4FF,&H00FFFFFF,&H00000000,&H64000000,-1,0,0,0,100,100,0,0,1,3,0,2,120,120,86,1"
	if got := styleLineOf(t, rec, ".ass"); got != want {
		t.Errorf("captions style line\n%q\nwant\n%q", got, want)
	}
	side := onlySidecar(t, to)
	if c := side["captions"].(map[string]any); c["style"] != "highlight" || c["style_file"] != nil {
		t.Errorf("sidecar captions %v", c)
	}
}

// onlySidecar reads the one sidecar in folder to.
func onlySidecar(t *testing.T, to string) map[string]any {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(to, "*.json"))
	if len(files) != 1 {
		t.Fatalf("sidecars %v, want one", files)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	side := map[string]any{}
	if err := json.Unmarshal(b, &side); err != nil {
		t.Fatal(err)
	}
	return side
}

// Each built-in style by name reaches the captions file of the cut: five
// different Style lines, the default's as it always was.
func TestClipCreateBuiltInStyles(t *testing.T) {
	_, src := withVideo(t)
	fakeFFmpegWithLibass(t)
	withWords(t, src)
	seen := map[string]string{}
	for _, st := range media.Styles {
		rec := recordArgs(t)
		code, env := trady(t, "clip", "create", "ep1", "--to", filepath.Join(t.TempDir(), st.Name), "--style", st.Name)
		if code != 0 || resultOf(env)["style"] != st.Name {
			t.Fatalf("--style %s: exit %d, %v", st.Name, code, env)
		}
		line := styleLineOf(t, rec, ".ass")
		if other, ok := seen[line]; ok || line == "" {
			t.Errorf("--style %s draws the style line of %s: %q", st.Name, other, line)
		}
		seen[line] = st.Name
	}
	if _, ok := seen["Style: Default,Arial,65,&H0000D4FF,&H00FFFFFF,&H00000000,&H64000000,-1,0,0,0,100,100,0,0,1,3,0,2,120,120,86,1"]; !ok {
		t.Errorf("--style highlight changed: %v", seen)
	}
}

// The round trip a person makes: export a built-in, change it, cut with
// the file. The cut uses the changed values, and the result, the dry run
// and the sidecar name the style and its file (the sidecar only its base
// name, so a shared clip does not carry a home path). The heading stands
// as long as the file says when --heading-for is not given.
func TestClipCreateWithStyleFile(t *testing.T) {
	_, src := withVideo(t)
	fakeFFmpegWithLibass(t)
	withWords(t, src)
	file := exportStyle(t, "boxed")
	b, _ := os.ReadFile(file)
	edited := strings.NewReplacer(`"name": "boxed"`, `"name": "brand"`, `"spoken": "#E0245E"`, `"spoken": "#00AAFF"`,
		`"for_sec": 3`, `"for_sec": 5`).Replace(string(b))
	if err := os.WriteFile(file, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "out")
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--style", file, "--heading-text", "Watch", "--dry-run")
	if d := dataOf(env); code != 0 || d["style"] != "brand" || d["style_file"] != file || d["heading_for"] != "5" {
		t.Fatalf("--dry-run: exit %d, %v", code, env)
	}
	rec := recordArgs(t)
	code, env = trady(t, "clip", "create", "ep1", "--to", to, "--style", file, "--heading-text", "Watch")
	if r := resultOf(env); code != 0 || r["style"] != "brand" || r["style_file"] != file {
		t.Fatalf("exit %d, %v", code, env)
	}
	if got := styleLineOf(t, rec, ".ass"); !strings.Contains(got, ",&H00FFAA00,&H00111111,") {
		t.Errorf("captions style line %q, want the edited spoken colour", got)
	}
	side := onlySidecar(t, to)
	if c := side["captions"].(map[string]any); c["style"] != "brand" || c["style_file"] != "boxed.json" {
		t.Errorf("sidecar captions %v", c)
	}
	if h := side["heading"].(map[string]any); h["end_sec"] != float64(5) {
		t.Errorf("sidecar heading %v, want it to stand 5 s", h)
	}
	// a run reads the style it was started with, not the file as it is
	// when the run gets to it
	if err := os.WriteFile(file, []byte("not a style"), 0o600); err != nil {
		t.Fatal(err)
	}
	flags := map[string]string{"--to": to, "--style": file, "--style-json": edited, "--captions": captionsBurn, "--overwrite": "true"}
	res := clipWork(t.Context(), src, flags, &runLog{w: io.Discard})
	if d, ok := res.data.(clipCreateData); res.err != nil || !ok || d.Style != "brand" || d.StyleFile != file {
		t.Errorf("the run after the file broke: %+v", res)
	}
}

// A broken, hostile or missing style file stops clip create before a run
// starts.
func TestClipCreateRefusesABadStyleFile(t *testing.T) {
	ctx, _ := withVideo(t)
	fakeFFmpegWithLibass(t)
	body := string(media.DefaultStyle.JSON())
	cases := []struct {
		name, file, code string
		exit             int
	}{
		{"unknown key", writeStyle(t, strings.Replace(body, `"format": 1,`, `"format": 1, "exec": "sh",`, 1)), codeStyleInvalid, out.ExitUsage},
		{"line break in the font", writeStyle(t, strings.Replace(body, `"font": "Arial"`, `"font": "Arial\n[Events]"`, 1)), codeStyleInvalid, out.ExitUsage},
		{"a folder", t.TempDir() + string(filepath.Separator), codeStyleInvalid, out.ExitUsage},
		{"missing", filepath.Join(t.TempDir(), "none.json"), codeFileNotFound, out.ExitNotFound},
	}
	for _, c := range cases {
		code, env := trady(t, "clip", "create", "ep1", "--style", c.file)
		if got, _, _ := errorOf(env); code != c.exit || got != c.code {
			t.Errorf("%s: exit %d, %v; want %s", c.name, code, env, c.code)
		}
	}
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("a refused style started a run: %v", runs)
	}
}

// The captions guide shows highlight's file as `style export` writes it,
// and names every built-in style in its table.
func TestCaptionsGuideShowsTheStyleFile(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "features", "captions.md"))
	if err != nil {
		t.Fatal(err)
	}
	guide := string(b)
	if !strings.Contains(guide, "```json\n"+string(media.DefaultStyle.JSON())+"```\n") {
		t.Error("docs/features/captions.md does not show the file `trady style export highlight` writes")
	}
	for _, s := range media.Styles {
		if !strings.Contains(guide, "| `"+s.Name+"`") {
			t.Errorf("docs/features/captions.md does not list the style %s", s.Name)
		}
	}
}

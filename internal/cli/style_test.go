package cli

import (
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/out"
)

func TestStyleListAndShow(t *testing.T) {
	withRecording(t, 600)
	code, env := trady(t, "style", "list")
	styles, _ := dataOf(env)["styles"].([]any)
	if code != 0 || len(styles) == 0 || styles[0].(map[string]any)["name"] != "highlight" {
		t.Fatalf("style list: exit %d, %v", code, env)
	}
	code, env = trady(t, "style", "show", "highlight")
	s, _ := dataOf(env)["style"].(map[string]any)
	if code != 0 || s["spoken"] != "#FFD400" || s["built_in"] != true || !strings.Contains(dataOf(env)["note"].(string), "word times") {
		t.Fatalf("style show: exit %d, %v", code, env)
	}
	code, env = trady(t, "style", "show", "neon")
	if c, _, _ := errorOf(env); code != out.ExitNotFound || c != codeStyleNotFound {
		t.Errorf("style show neon: exit %d, %v", code, env)
	}
}

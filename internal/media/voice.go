package media

import (
	"context"
	"os"
	"os/exec"
	"strings"

	"github.com/sgnd/trady/internal/store"
)

// VoiceModelEnv names the file of the voice detection model: a Silero VAD
// model in whisper.cpp's own form. Trady looks nowhere else for it.
const VoiceModelEnv = "TRADY_VAD_MODEL"

// VoiceModelPath is the file VoiceModelEnv names, or "" when it names none
// the file is not there, or the path is relative.
func VoiceModelPath() string {
	p := os.Getenv(VoiceModelEnv)
	if st, err := os.Stat(p); p == "" || RelativePath(VoiceModelEnv) || err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return p
}

// WhisperHasVoice says whether the whisper-cli on PATH has voice detection:
// its help names the option. Older ones have none.
func WhisperHasVoice(ctx context.Context) bool {
	whisper := WhisperPath()
	if whisper == "" {
		return false
	}
	cmd := exec.CommandContext(ctx, whisper, "-h") // #nosec G204 -- whisper-cli from PATH, fixed arguments
	cmd.Env = store.ChildEnv()
	help, _ := cmd.CombinedOutput() // its exit code says nothing: only the help is read
	return strings.Contains(string(help), "--vad-model")
}

// voiceArgs are whisper-cli's arguments that make it leave out what the
// voice detection model hears as no speech; none without a model.
func voiceArgs(model string) []string {
	if model == "" {
		return nil
	}
	return []string{"--vad", "--vad-model", model}
}

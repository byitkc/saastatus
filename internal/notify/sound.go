package notify

import (
	"bytes"
	"embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// The bundled chimes: a falling one for trouble, a rising one for recoveries.
//
//go:embed sounds/*.wav
var sounds embed.FS

// soundFile returns the file to play: configured when set (it must exist), else the bundled
// chime `name`, written into dir because players need a path.
func soundFile(configured, dir, name string) (string, error) {
	if configured != "" {
		if strings.HasPrefix(configured, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			configured = filepath.Join(home, configured[2:])
		}
		if _, err := os.Stat(configured); err != nil {
			return "", fmt.Errorf("sound file: %w", err)
		}
		return configured, nil
	}
	data, err := sounds.ReadFile("sounds/" + name)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return path, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, data, 0o644)
}

// players are the commands that can play file, in order of preference.
func players(file string) [][]string {
	switch runtime.GOOS {
	case "darwin":
		return [][]string{{"afplay", file}}
	case "windows":
		// SoundPlayer plays WAV only.
		script := "(New-Object Media.SoundPlayer '" + strings.ReplaceAll(file, "'", "''") + "').PlaySync()"
		return [][]string{{"powershell", "-NoProfile", "-NonInteractive", "-Command", script}}
	default:
		return [][]string{{"pw-play", file}, {"paplay", file}, {"aplay", "-q", file}}
	}
}

// play plays file with the first installed player and waits for it to finish.
func play(file string) error {
	candidates := players(file)
	var tried []string
	for _, argv := range candidates {
		bin, err := exec.LookPath(argv[0])
		if err != nil {
			tried = append(tried, argv[0])
			continue
		}
		if out, err := exec.Command(bin, argv[1:]...).CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %w: %s", argv[0], err, bytes.TrimSpace(out))
		}
		return nil
	}
	return fmt.Errorf("no sound player found (tried %s)", strings.Join(tried, ", "))
}

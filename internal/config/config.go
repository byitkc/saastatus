// Package config loads the YAML file listing the status pages to watch.
package config

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/byitkc/saastatus/internal/source"
	"go.yaml.in/yaml/v3"
)

// Default is the config written on first run.
//
//go:embed default.yaml
var Default []byte

const (
	defaultInterval = 5 * time.Minute
	defaultTimeout  = 15 * time.Second
)

// The check interval's bounds, and the step the TUI's +/- change it by.
const (
	MinInterval  = time.Minute
	MaxInterval  = 10 * time.Minute
	IntervalStep = 30 * time.Second
)

// ClampInterval keeps d within MinInterval and MaxInterval.
func ClampInterval(d time.Duration) time.Duration { return min(max(d, MinInterval), MaxInterval) }

// Config is a loaded, validated config file.
type Config struct {
	// Interval is how often every page is checked until +/- in the TUI saves another.
	Interval time.Duration
	// Timeout bounds each page's check.
	Timeout       time.Duration
	Notifications Notifications
	// Sources are the pages to watch, without duplicates, in file order.
	Sources []source.Entry
	// UnknownKinds are the sources' kinds without an adapter, once each, in file order. Their
	// pages show as errors.
	UnknownKinds []string
}

// Notifications configures what happens when a page's status changes.
type Notifications struct {
	// Desktop shows a desktop notification.
	Desktop bool
	// Sound plays a chime: AlertSound for trouble, RecoverySound for recoveries.
	Sound bool
	// AlertSound and RecoverySound are sound file paths; empty means the bundled chime.
	AlertSound    string
	RecoverySound string
}

type file struct {
	Interval      *time.Duration `yaml:"interval"`
	Timeout       *time.Duration `yaml:"timeout"`
	Notifications struct {
		Desktop       *bool  `yaml:"desktop"`
		Sound         *bool  `yaml:"sound"`
		AlertSound    string `yaml:"alert_sound"`
		RecoverySound string `yaml:"recovery_sound"`
	} `yaml:"notifications"`
	Sources []struct {
		Kind       string   `yaml:"kind"`
		URL        string   `yaml:"url"`
		Name       string   `yaml:"name"`
		Components []string `yaml:"components"`
	} `yaml:"sources"`
}

// DefaultPath is config.yaml in the user's config directory (~/.config/saastatus on Linux).
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "saastatus", "config.yaml"), nil
}

// LoadOrCreate loads path, first writing Default there when it doesn't exist. created reports
// whether it did.
func LoadOrCreate(path string) (cfg Config, created bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return Config{}, false, err
		}
		if err := os.WriteFile(path, Default, 0o644); err != nil {
			return Config{}, false, err
		}
		data, created = Default, true
	} else if err != nil {
		return Config{}, false, err
	}
	cfg, err = Parse(data)
	if err != nil {
		return Config{}, created, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, created, nil
}

// Parse reads and validates a config file's contents. Unknown keys are errors, so typos surface.
func Parse(data []byte) (Config, error) {
	var f file
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, err
	}

	cfg := Config{
		Interval: defaultInterval,
		Timeout:  defaultTimeout,
		Notifications: Notifications{
			Desktop:       true,
			Sound:         true,
			AlertSound:    strings.TrimSpace(f.Notifications.AlertSound),
			RecoverySound: strings.TrimSpace(f.Notifications.RecoverySound),
		},
	}
	if f.Interval != nil {
		if *f.Interval != ClampInterval(*f.Interval) {
			return Config{}, fmt.Errorf("interval %s is outside %s to %s", *f.Interval, MinInterval, MaxInterval)
		}
		cfg.Interval = *f.Interval
	}
	if f.Timeout != nil {
		if *f.Timeout <= 0 {
			return Config{}, fmt.Errorf("timeout must be positive, got %s", *f.Timeout)
		}
		cfg.Timeout = *f.Timeout
	}
	if f.Notifications.Desktop != nil {
		cfg.Notifications.Desktop = *f.Notifications.Desktop
	}
	if f.Notifications.Sound != nil {
		cfg.Notifications.Sound = *f.Notifications.Sound
	}

	seen := map[string]bool{}
	for i, s := range f.Sources {
		if strings.TrimSpace(s.URL) == "" {
			return Config{}, fmt.Errorf("sources[%d]: url is required", i)
		}
		raw, err := source.NormalizeURL(s.URL)
		if err != nil {
			return Config{}, fmt.Errorf("sources[%d]: %w", i, err)
		}
		kind := strings.ToLower(strings.TrimSpace(s.Kind))
		if kind == "" {
			return Config{}, fmt.Errorf("sources[%d]: kind is required, one of %s (saastatus-kind %s finds it)",
				i, strings.Join(source.Kinds(), ", "), raw)
		}
		if !source.Supported(kind) && !slices.Contains(cfg.UnknownKinds, kind) {
			cfg.UnknownKinds = append(cfg.UnknownKinds, kind)
		}
		filter, err := source.NewFilter(s.Components)
		if err != nil {
			return Config{}, fmt.Errorf("sources[%d].components: %w", i, err)
		}
		id := kind + " " + raw
		// A repeated page keeps its first entry.
		if seen[id] {
			continue
		}
		seen[id] = true
		cfg.Sources = append(cfg.Sources, source.Entry{
			ID: id, Kind: kind, URL: raw, DisplayName: strings.TrimSpace(s.Name), Filter: filter,
		})
	}
	return cfg, nil
}

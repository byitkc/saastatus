// Command saastatus watches SaaS and cloud provider status pages in a terminal UI.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/byitkc/saastatus/internal/config"
	"github.com/byitkc/saastatus/internal/notify"
	"github.com/byitkc/saastatus/internal/source"
	"github.com/byitkc/saastatus/internal/state"
	"github.com/byitkc/saastatus/internal/tui"
)

// version is set by release builds (GoReleaser passes -X main.version=…).
var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "saastatus:", err)
		os.Exit(1)
	}
}

// buildVersion is the release version, else the module version `go install …@v1.2.3` records.
func buildVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}

func run() error {
	defaultPath, err := config.DefaultPath()
	if err != nil {
		return err
	}
	path := flag.String("config", defaultPath, "config file; created with example sources if missing")
	once := flag.Bool("once", false, "check every page once, print the results and exit")
	asJSON := flag.Bool("json", false, "print the last saved check as JSON and exit; with --once, check first")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("saastatus", buildVersion())
		return nil
	}

	cfg, created, err := config.LoadOrCreate(*path)
	if err != nil {
		return err
	}
	if created {
		fmt.Fprintln(os.Stderr, "saastatus: wrote a starter config to", *path)
	}
	for _, kind := range cfg.UnknownKinds {
		fmt.Fprintf(os.Stderr, "saastatus: warning: %s: unknown source kind %q, its pages show as errors (supported: %s)\n",
			*path, kind, strings.Join(source.Kinds(), ", "))
	}
	checker := source.NewChecker(&http.Client{}, cfg.Timeout)
	dir, err := state.Dir()
	if err != nil {
		return err
	}
	stars, err := state.LoadStars(dir)
	if err != nil {
		return err
	}
	hidden, err := state.LoadHidden(dir)
	if err != nil {
		return err
	}
	acks, err := state.LoadAcks(dir)
	if err != nil {
		return err
	}
	marks := tui.Marks{Stars: stars, Hidden: hidden, Acks: acks}
	settings, err := state.LoadSettings(dir)
	if err != nil {
		return err
	}
	snapshot, err := state.LoadSnapshot(dir)
	if err != nil {
		return err
	}

	if *once {
		statuses := checker.CheckAll(context.Background(), cfg.Sources)
		at := time.Now()
		if *asJSON {
			err = tui.WriteJSON(os.Stdout, at, statuses, marks)
		} else {
			err = tui.PrintReport(os.Stdout, statuses, marks, lipgloss.HasDarkBackground(os.Stdin, os.Stdout))
		}
		if err != nil {
			return err
		}
		return snapshot.Save(at, statuses)
	}
	if *asJSON {
		statuses, _ := snapshot.Restore(cfg.Sources)
		return tui.WriteJSON(os.Stdout, snapshot.CheckedAt, statuses, marks)
	}

	var notifier *notify.Notifier
	if cfg.Notifications.Desktop || cfg.Notifications.Sound {
		if notifier, err = notify.New(cfg.Notifications, dir); err != nil {
			return err
		}
	}
	_, err = tea.NewProgram(tui.New(cfg, checker, notifier, marks, settings, snapshot)).Run()
	return err
}

// Command saastatus watches SaaS and cloud provider status pages in a terminal UI.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/byitkc/saastatus/internal/config"
	"github.com/byitkc/saastatus/internal/notify"
	"github.com/byitkc/saastatus/internal/source"
	"github.com/byitkc/saastatus/internal/state"
	"github.com/byitkc/saastatus/internal/tui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "saastatus:", err)
		os.Exit(1)
	}
}

func run() error {
	defaultPath, err := config.DefaultPath()
	if err != nil {
		return err
	}
	path := flag.String("config", defaultPath, "config file; created with example sources if missing")
	once := flag.Bool("once", false, "check every page once, print the results and exit")
	flag.Parse()

	cfg, created, err := config.LoadOrCreate(*path)
	if err != nil {
		return err
	}
	if created {
		fmt.Fprintln(os.Stderr, "saastatus: wrote a starter config to", *path)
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

	if *once {
		statuses := checker.CheckAll(context.Background(), cfg.Sources)
		return tui.PrintReport(os.Stdout, statuses, stars, lipgloss.HasDarkBackground(os.Stdin, os.Stdout))
	}

	var notifier *notify.Notifier
	if cfg.Notifications.Desktop || cfg.Notifications.Sound {
		if notifier, err = notify.New(cfg.Notifications, dir); err != nil {
			return err
		}
	}
	_, err = tea.NewProgram(tui.New(cfg, checker, notifier, stars)).Run()
	return err
}

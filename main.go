// Command saastatus watches SaaS and cloud provider status pages in a terminal UI.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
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
	code, err := run()
	if err != nil {
		fmt.Fprintln(os.Stderr, "saastatus:", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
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

// run returns the exit status: 0, or with --exit-code the status's Nagios code. An error exits 1,
// or 3 (unknown) with --exit-code.
func run() (code int, err error) {
	defaultPath, err := config.DefaultPath()
	if err != nil {
		return 0, err
	}
	path := flag.String("config", defaultPath, "config file; created with example sources if missing")
	once := flag.Bool("once", false, "check every page once, print the results and exit")
	asJSON := flag.Bool("json", false, "print the last saved check as JSON and exit; with --once, check first")
	watch := flag.Bool("watch", false, "check and notify on the TUI's schedule without a screen, logging each check, until interrupted")
	exitCode := flag.Bool("exit-code", false, "with --once or --json: exit 0 OK, 1 minor, 2 major or critical, 3 unreachable or unknown")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	defer func() {
		if err != nil && *exitCode {
			code = tui.ExitUnknown
		}
	}()
	if *showVersion {
		fmt.Println("saastatus", buildVersion())
		return 0, nil
	}
	switch {
	case *watch && (*once || *asJSON):
		return 0, errors.New("--watch can't be combined with --once or --json")
	case *exitCode && !*once && !*asJSON:
		return 0, errors.New("--exit-code needs --once or --json")
	}

	if isTerminal(os.Stdin) && isTerminal(os.Stderr) {
		if err := offerKinds(*path); err != nil {
			return 0, err
		}
	}
	cfg, created, err := config.LoadOrCreate(*path)
	if err != nil {
		return 0, err
	}
	if created {
		fmt.Fprintln(os.Stderr, "saastatus: wrote a starter config to", *path)
	}
	for _, kind := range cfg.UnknownKinds {
		fmt.Fprintf(os.Stderr, "saastatus: warning: %s: unknown source kind %q, its pages show as errors (supported: %s)\n",
			*path, kind, strings.Join(source.Kinds(), ", "))
	}
	checker := source.NewChecker(&http.Client{}, cfg.Timeout, cfg.MaintenanceLookahead)
	dir, err := state.Dir()
	if err != nil {
		return 0, err
	}
	stars, err := state.LoadStars(dir)
	if err != nil {
		return 0, err
	}
	hidden, err := state.LoadHidden(dir)
	if err != nil {
		return 0, err
	}
	acks, err := state.LoadAcks(dir)
	if err != nil {
		return 0, err
	}
	marks := tui.Marks{Stars: stars, Hidden: hidden, Acks: acks}
	settings, err := state.LoadSettings(dir)
	if err != nil {
		return 0, err
	}
	snapshot, err := state.LoadSnapshot(dir)
	if err != nil {
		return 0, err
	}

	// status is the exit status statuses give, checked at at.
	status := func(at time.Time, statuses []source.Status) int {
		if !*exitCode {
			return 0
		}
		return tui.ExitCode(at, statuses)
	}
	if *once {
		prev, _ := snapshot.Restore(cfg.Sources)
		statuses := source.Carry(prev, checker.CheckAll(context.Background(), cfg.Sources))
		at := time.Now()
		if *asJSON {
			err = tui.WriteJSON(os.Stdout, at, statuses, marks)
		} else {
			err = tui.PrintReport(os.Stdout, at, statuses, marks, lipgloss.HasDarkBackground(os.Stdin, os.Stdout))
		}
		if err != nil {
			return 0, err
		}
		return status(at, statuses), snapshot.Save(at, statuses)
	}
	if *asJSON {
		statuses, _ := snapshot.Restore(cfg.Sources)
		return status(snapshot.CheckedAt, statuses), tui.WriteJSON(os.Stdout, snapshot.CheckedAt, statuses, marks)
	}

	var notifier *notify.Notifier
	if cfg.Notifications.Desktop || cfg.Notifications.Sound {
		if notifier, err = notify.New(cfg.Notifications, dir); err != nil {
			return 0, err
		}
	}
	if *watch {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return 0, tui.Watch(ctx, cfg, checker, notifier, marks, settings, snapshot, os.Stdout)
	}
	_, err = tea.NewProgram(tui.New(cfg, checker, notifier, marks, settings, snapshot)).Run()
	return 0, err
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// offerKinds asks whether to detect the kinds of path's sources that have none (what
// saastatus-kind does) and writes the ones found into the file. A missing or unparsable file is
// left for config.LoadOrCreate to handle.
func offerKinds(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	missing, err := config.FindMissingKinds(data)
	if err != nil || len(missing) == 0 {
		return nil
	}
	fmt.Fprintf(os.Stderr, "saastatus: %s: %d source(s) have no kind:\n", path, len(missing))
	urls := make([]string, len(missing))
	for i, m := range missing {
		urls[i] = m.URL
		fmt.Fprintln(os.Stderr, "  "+m.URL)
	}
	fmt.Fprint(os.Stderr, "Detect them with saastatus-kind and save them to the config? [Y/n] ")
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(answer)); a != "" && a != "y" && a != "yes" {
		return nil
	}

	kinds, errs := source.NewChecker(&http.Client{}, config.DefaultTimeout, 0).DetectAll(context.Background(), urls)
	found := 0
	for i, err := range errs {
		if err != nil {
			fmt.Fprintf(os.Stderr, "saastatus: %s: %v\n", urls[i], err)
			continue
		}
		found++
		fmt.Fprintf(os.Stderr, "saastatus: %s: kind %s\n", urls[i], kinds[i])
	}
	if found == 0 {
		return nil
	}
	if err := os.WriteFile(path, config.SetKinds(data, missing, kinds), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "saastatus: saved %d kind(s) to %s\n", found, path)
	return nil
}

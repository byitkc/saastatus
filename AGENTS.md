# AGENTS.md

How to run saastatus and read its output from a script or another agent. The README has the full user docs; this is the short version.

## What it is

A Go CLI that checks SaaS/cloud status pages (Atlassian Statuspage, Status.io, Microsoft 365/Azure, Railway) and shows them in a Bubble Tea TUI. It can also print one report and exit, as text or JSON.

## Running it

| Command | Use it when | Network | Writes |
|---|---|---|---|
| `saastatus` | A human wants the interactive TUI. Needs a real terminal (TTY); never run it from a non-interactive shell. | yes, every interval | `statuses.json` after each check, plus TUI state |
| `saastatus --json` | You need the current state, fast and often (status bars, polling). Prints the last saved check. | no | nothing (besides the starter config, below) |
| `saastatus --once --json` | You need fresh data and can wait for the network. | yes, once | `statuses.json` |
|`saastatus --once`|A human-readable, coloured text report. Don't parse it; use `--json`.|yes, once|`statuses.json`|
|`saastatus --once --exit-code` / `--json --exit-code`|A monitoring check: the exit status is the result (below).|as without it|as without it|
|`saastatus --watch`|Headless checking and notifications (a service). Logs a line per check to stdout; runs until SIGINT/SIGTERM, then exits 0. Don't run it alongside the TUI.|yes, every interval|`statuses.json` after each check, plus notification state|
|`saastatus --version`|Version check.|no|nothing|
| `saastatus-kind URL...` | Finding the `kind` for a new config entry. Prints a pasteable `- kind: … / url: …` entry per URL; exit 1 (reason on stderr) when a URL matches no format. | yes, once | nothing |

- Build or install: `go build -o saastatus .` or `make install` (puts both binaries in `~/.local/bin`). `go run . --json` and `go run ./cmd/saastatus-kind URL` work from a clone.
- Every config source needs a `kind`; a missing one is a config error (exit 1). Run interactively (stdin and stderr are terminals), saastatus first offers to detect missing kinds and write them into the config; from a script it never prompts. An unsupported kind only warns on stderr and shows as an error on that page.
- `--config path` picks another config file. With no flag, it's `~/.config/saastatus/config.yaml`; if that is missing, the first run writes a starter config there and says so on stderr.
- A `--once` run takes at most the config's `timeout` (default 15s), because every page is checked concurrently.
- Exit status is 0 even when pages are down or unreachable: read the output for that. Non-zero (1) means saastatus itself failed (bad config, corrupt state file, I/O error); the reason is on stderr, prefixed `saastatus:`.
- With `--exit-code` (needs `--once` or `--json`) the exit status is Nagios-style instead: 0 all operational or maintenance, 1 a page minor, 2 a page major/critical, 3 a page unreachable, nothing checked yet, or saastatus itself failed.
- Only the TUI and `--watch` raise desktop notifications and chimes. `--once` and `--json` never do.

## Fresh data vs. `--json`

`--json` without `--once` only reads `statuses.json`, so it is only as current as the last check. Something has to keep checking:

- the TUI or `saastatus --watch` running somewhere (they check every `interval`, 5m by default), or
- a scheduled `saastatus --once` (cron, systemd timer).

Use `checked_at` in the output to judge how old the data is; it is `null` when nothing has been checked yet.

## JSON output

Stable, snake_case, one object on stdout:

```jsonc
{
  "checked_at": "2026-12-12T10:32:19-06:00",   // RFC 3339; null before the first check
  "summary": {
    "indicator": "critical",  // worst page state: none | maintenance | minor | major | critical
    "text": "2 issues",       // e.g. "All operational", "1 unreachable", "Not checked yet"
    "issues": 2,              // pages that are minor/major/critical/maintenance
    "unreachable": 0          // pages whose check failed
  },
  "pages": [                  // TUI order: starred first, then worst first, then by name
    {
      "id": "statuspage https://www.githubstatus.com",  // "<kind> <url>", unique
      "name": "GitHub",
      "url": "https://www.githubstatus.com",
      "section": "degraded",  // starred | critical | degraded | info | unreachable | acknowledged | operational | checking
      "indicator": "major",   // none | minor | major | critical | maintenance | unknown
      "label": "Major",       // human word: Operational, Minor, Major, Critical, Maintenance, Error, Checking
      "description": "Partial System Outage",
      "error": "HTTP 500",    // present only when the last check failed; indicator is then "unknown" unless stale
      "stale": false,         // last check failed, showing the previous good one (up to 2 failures in a row)
      "starred": false,
      "components": [{ "name": "Actions", "status": "partial_outage" }],  // affected components only
      "incidents": [{
        "id": "…", "name": "…", "status": "investigating", "impact": "major", "url": "…",
        "updated_at": "…",    // omitted when the page doesn't give one
        "started_at": "…",    // omitted when the page doesn't give one
        "ends_at": "…",       // maintenance only, when scheduled to end; else omitted
        "update": "…",        // the vendor's latest update text; omitted when none
        "components": ["Actions"],
        "acknowledged": false // acknowledged in the TUI and unchanged since; "acknowledged" section = all are
      }],
      "upcoming": [{          // maintenance starting within maintenance_lookahead (default 24h)
        "id": "…", "name": "…", "url": "…", "starts_at": "…", "ends_at": "…", "components": []
      }],                     // ends_at omitted when the page doesn't give one
      "hidden_incidents": 0,  // incidents the user hid in the TUI (not listed in "incidents")
      "filtered": 0           // components/incidents left out by the config's components filter
    }
  ]
}
```

`components`, `incidents`, `upcoming` and `pages` are always arrays, never `null`. A page with `indicator: "unknown"` and no `error` hasn't been checked yet (it was added to the config after the last check).

Handy `jq` filters:

```sh
saastatus --json | jq -r '.summary.text'                                         # one-line status
saastatus --json | jq -r '.summary.indicator'                                    # for colouring an icon
saastatus --json | jq -r '.pages[] | select(.indicator != "none") | "\(.name): \(.label)"'
saastatus --json | jq -r '.pages[].incidents[] | "\(.name) \(.url)"'
```

Do not parse `statuses.json` directly: it is internal state and its layout can change. `--json` is the interface.

## Files

| Path | What |
|---|---|
| `~/.config/saastatus/config.yaml` (`$XDG_CONFIG_HOME/saastatus/`) | Pages to watch, interval, timeout, notifications. Unknown keys are errors. |
| `~/.local/state/saastatus/` (`$XDG_STATE_HOME/saastatus/`) | `statuses.json` (last check), `stars.json`, `hidden.json`, `settings.json` (interval set with `+`/`-`), `state.json` (last notified state) |

To experiment without touching the user's real config or state, point both at a temp dir:

```sh
XDG_CONFIG_HOME=$(mktemp -d) XDG_STATE_HOME=$(mktemp -d) saastatus --once --json
```

## Developing

Go, module `github.com/byitkc/saastatus`. CI runs these; run them before pushing:

```sh
gofmt -l .        # must print nothing
go vet ./...
go test ./...
govulncheck ./... # or: go run golang.org/x/vuln/cmd/govulncheck@latest ./...
```

Layout: `main.go` (flags), `cmd/saastatus-kind` (kind finder), `internal/config` (YAML), `internal/source` (one adapter per status page format), `internal/state` (files in the state dir), `internal/notify`, `internal/tui` (TUI, `--once` text report, `--json` output in `json.go`).

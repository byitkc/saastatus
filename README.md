# saastatus

A terminal status board for SaaS and cloud provider status pages, built with [Bubble Tea](https://github.com/charmbracelet/bubbletea). It groups every configured page by status, shows the selected page's incidents and affected components, re-checks them on an interval, and raises a desktop notification and a chime when a page's status changes.

```sh
go install github.com/byitkc/saastatus@latest   # or download a build from the GitHub Releases page
go install github.com/byitkc/saastatus/cmd/saastatus-kind@latest   # the kind finder (below)
make install               # from a clone: build and install both to ~/.local/bin (BINDIR=… to change)
saastatus                  # the TUI
saastatus --once           # check every page once, print a report and exit
saastatus --json           # print the last saved check as JSON and exit, without checking
saastatus --once --json    # check every page once, print it as JSON and exit
saastatus --once --exit-code   # …and exit 0 OK, 1 minor, 2 major/critical, 3 unknown (Nagios-style)
saastatus --watch          # check and notify on schedule without a screen (e.g. a systemd service)
saastatus --config path    # use another config file
saastatus --version
```

## The list

Pages are listed in sections, worst first within each:

| Section | Holds |
|---|---|
| ⭐ Starred | pages you starred with `s`, whatever their status |
| 🔥 Critical | `critical` |
| 🐢 Degraded | `major`, then `minor` |
| 🔧 Info | `maintenance`, and operational pages with maintenance coming up (below) |
| 👻 Unreachable | pages whose check failed 3 times in a row, or whose first check failed |
| 👀 Acknowledged | pages in trouble whose incidents you all acknowledged (below) |
| ✅ Operational | everything else; folded into one line until you unfold it with `c` |

A failed check (a timeout, a connection error, an HTTP error) doesn't empty a page at once: server errors and connection errors are retried once within the `timeout`, and a page that still fails keeps its last good results, marked ⚠ and STALE with the error, until 3 checks in a row have failed.

Select the folded Operational line to see which pages it holds. Stars are saved in `$XDG_STATE_HOME/saastatus/stars.json` (`~/.local/state/saastatus/` by default) and also order `--once`'s report.

## Keys

| Key | Action |
|---|---|
| `↑`/`k`, `↓`/`j`, `g`, `G` | Move through the list |
| `pgup`/`ctrl+u`, `pgdn`/`ctrl+d` | Scroll the details |
| `s` | Star or unstar the selected page |
| `a` | Acknowledge all of the selected page's incidents, or take that back when all are |
| `c` | Fold or unfold the Operational section (`enter` on its folded line does too) |
| `r` | Check every page now |
| `+`/`-` | Check every page 30s less/more often, from 1m to 10m; the next check moves to match |
| `o`/`enter` | Open the selected status page |
| `1`–`9` | Open that incident |
| `tab` | Select the page's incidents (below) |
| `H` | Show or leave out hidden incidents |
| `?` | All keys |
| `q` | Quit |

The interval chosen with `+`/`-` is saved in `$XDG_STATE_HOME/saastatus/settings.json` and replaces the config's `interval` from then on; the status line shows the interval in use.

Every check's results and time (the TUI's and `--once`'s) are saved in `$XDG_STATE_HOME/saastatus/statuses.json`. The TUI starts with them on screen and keeps the schedule: the next check runs once the interval has passed since the saved one, or right away when a page was added, renamed or refiltered in the config since.

### JSON output

`--json` prints the last saved check without touching the network, so a status bar can run it as often as it likes while the TUI (or a scheduled `--once`) keeps it current; `checked_at` says how old it is. `--once --json` checks first. Pages come in the TUI's order and hidden incidents are left out, as in `--once`'s report.

```jsonc
{
  "checked_at": "2026-12-12T10:24:35.59-06:00",  // null before the first check
  "summary": {
    "indicator": "major",          // worst of none, maintenance, minor, major, critical
    "text": "2 issues",            // as the TUI's header says it; "Not checked yet" before the first check
    "issues": 2,                   // pages degraded or under maintenance
    "unreachable": 0               // pages whose check failed
  },
  "pages": [
    {
      "id": "statuspage https://www.githubstatus.com",
      "name": "GitHub",
      "url": "https://www.githubstatus.com",
      "section": "degraded",       // starred, critical, degraded, info, unreachable, acknowledged, operational, checking
      "indicator": "major",        // none, minor, major, critical, maintenance, unknown (failed or not checked yet)
      "label": "Major",
      "description": "Partial System Outage",
      "error": "HTTP 500",         // only when the last check failed
      "stale": false,              // the last check failed; the rest is the last good check's
      "starred": false,
      "components": [{ "name": "Actions", "status": "partial_outage" }],
      "incidents": [{
        "id": "…", "name": "…", "status": "investigating", "impact": "major", "url": "…",
        "updated_at": "…",         // omitted when the page doesn't say
        "started_at": "…",         // omitted when the page doesn't say
        "ends_at": "…",            // a maintenance's scheduled end; omitted when the page doesn't say
        "update": "…",             // the vendor's latest update; omitted when the page doesn't say
        "components": ["Actions"],
        "acknowledged": false      // acknowledged with a, and not updated or escalated since
      }],
      "upcoming": [{               // maintenance starting within maintenance_lookahead
        "id": "…", "name": "…", "url": "…", "starts_at": "…",
        "ends_at": "…",            // omitted when the page doesn't say
        "components": []
      }],
      "hidden_incidents": 0,       // hidden with x
      "filtered": 0                // left out by the source's components filter
    }
  ]
}
```

### Incidents

`tab` moves the keyboard to the details pane's incidents; the pane's border turns pink.

| Key | Action |
|---|---|
| `↑`/`k`, `↓`/`j`, `g`, `G` | Move through the incidents (the details scroll to follow) |
| `o`/`enter` | Open the selected incident |
| `a` | Acknowledge the selected incident, or take that back |
| `x` | Hide the selected incident, or unhide it while hidden ones are shown |
| `H` | Show or leave out hidden incidents |
| `tab`/`esc` | Back to the list |

Hiding only tidies the details: the page keeps its status and still notifies. Hidden incidents are left out of `--once`'s report too, and saved in `$XDG_STATE_HOME/saastatus/hidden.json`; one is forgotten once its page stops reporting it.

### Acknowledging

An acknowledged incident shows a ✓. Once every incident of a page in trouble (critical, degraded or maintenance) is acknowledged or hidden, the page moves to the Acknowledged section, above Operational; a starred page stays pinned instead and shows 🔕. A page with affected components but no incidents has nothing to acknowledge and stays where it is.

An acknowledgement lasts until the vendor updates the incident (a new update time or state), the incident is escalated to a worse impact, or it clears. When one ends for an update or escalation, saastatus raises a notification and plays the alert chime, unless the page's status changed in the same check and already notified. Acknowledgements are saved in `$XDG_STATE_HOME/saastatus/acks.json` and also apply to `--once`'s report and `--json`. Those only read them: an incident updated or escalated since its acknowledgement shows as unacknowledged there, and the TUI's next check forgets the acknowledgement and notifies.

## Configuration

`~/.config/saastatus/config.yaml` (your OS's config directory elsewhere). The first run writes a starter file there.

```yaml
interval: 5m      # how often every page is checked, 1m to 10m, until +/- in the TUI saves another
timeout: 15s      # per-page check timeout
maintenance_lookahead: 72h  # how far ahead scheduled maintenance is listed; 0 lists none

notifications:
  desktop: true   # desktop notification on each status change
  sound: true     # chime on each status change
  # alert_sound: /path/to/alert.wav       replaces the bundled falling chime
  # recovery_sound: /path/to/recovery.wav replaces the bundled rising chime

sources:
  - kind: statuspage                      # required; saastatus-kind finds it (below)
    url: https://www.githubstatus.com
  - kind: statuspage
    url: https://www.cloudflarestatus.com
    components:                           # optional; show only these components
      - Cloudflare Sites and Services
      - North America
  - kind: statusio
    url: https://status.connectwise.com
  - kind: microsoft
    url: https://status.cloud.microsoft/m365
    name: M365                            # optional; replaces the page's own name
```

Unknown keys are errors, so typos don't go unnoticed. A repeated `kind` + `url` keeps its first entry.

`components` limits a page to the components you care about, such as Cloudflare's global services and North American locations. Each pattern matches a component name or its group (Statuspage names components `Group / Component`), ignoring case, and `*` matches any text (`Automate*` matches Status.io's `Automate (EMEA)`). Affected components outside the patterns are hidden, as are Statuspage incidents that affect only hidden components. A page whose trouble is all hidden counts as operational and doesn't notify; the details pane says how much was hidden.

| Kind | Format | What saastatus reads |
|---|---|---|
| `statuspage` | [Atlassian Statuspage](https://www.atlassian.com/software/statuspage) | `<url>/api/v2/summary.json` |
| `statusio` | [Status.io](https://status.io) | the page id from `<url>`'s HTML, then `https://api.status.io/1.0/status/<page id>` |
| `microsoft` | [Microsoft service health](https://status.cloud.microsoft) | `/api/posts/<card>` for `/m365` (default) or `/azure` |
| `railway` | [Railway status](https://status.railway.com) | `<url>/api/status`: active incidents and in-progress maintenance, rated by the worst component impact |
| `aws` | [AWS Health Dashboard](https://health.aws.amazon.com/health/status) | `/public/currentevents` on `<url>`'s host: open events, rated by the worst event status. Components are `<region code> / <service>` (`us-east-1 / Amazon EC2`; `global` for events outside a region), so `components: ["us-*", "ca-*", "mx-*", "global"]` keeps North America |

Microsoft's public page only posts widespread outages; incidents for a single service (Exchange Online, Teams, …) appear only in your tenant's Service health.

Every source needs a `kind`; a source without one is a config error. When saastatus runs in a terminal and finds sources without a `kind`, it lists them and offers to detect them (as `saastatus-kind` does) and save the kinds it finds into the config file, leaving comments and formatting as they were. A source with a kind saastatus doesn't support shows as an error on its row, with a warning at the top right of the TUI (and on stderr).

### Finding a page's kind

`saastatus-kind` probes each URL with every format and prints a `sources` entry for the one that matches, ready to paste:

```sh
$ saastatus-kind https://www.githubstatus.com https://status.connectwise.com
- kind: statuspage
  url: https://www.githubstatus.com
- kind: statusio
  url: https://status.connectwise.com
```

A URL no format matches is reported on stderr with why each kind didn't match, and the exit status is 1. `--timeout` (default 15s) bounds each probe.

## Headless

`--watch` does what the TUI does without a screen: it checks every page on the same schedule (the config's `interval`, or the one saved with `+`/`-`), saves each check for `--json`, raises the same desktop notifications and chimes, and logs one line per check to stdout, e.g. `checked: 2 issues (GitHub: Major; Cloudflare: Minor)`. It runs until interrupted (Ctrl-C or SIGTERM) and exits 0. Run it or the TUI, not both: each would notify.

A systemd user service, `~/.config/systemd/user/saastatus.service`:

```ini
[Unit]
Description=saastatus status page watcher

[Service]
ExecStart=%h/.local/bin/saastatus --watch
Restart=on-failure

[Install]
WantedBy=default.target
```

```sh
systemctl --user enable --now saastatus
journalctl --user -u saastatus -f
```

### Exit codes

`--exit-code` with `--once` or `--json` sets the exit status from the results, as a Nagios plugin (or an RMM condition script) expects:

| Exit | When |
|---|---|
| 0 | every page operational or under maintenance |
| 1 | a page is `minor` |
| 2 | a page is `major` or `critical` |
| 3 | otherwise a page couldn't be checked, nothing has been checked yet, or saastatus itself failed |

A stale page counts at its last good status. Without `--exit-code`, the exit status is 0 unless saastatus itself fails (1).

## Notifications

A page notifies when it degrades (including on the first check, if it is already degraded), when it changes between degraded states (minor → major), when a page in trouble opens another incident without its status changing, and when it recovers. A page that can't be checked shows its error but never notifies. The last notified state is kept in `$XDG_STATE_HOME/saastatus/state.json` (`~/.local/state/saastatus/` by default), so restarting doesn't repeat notifications.

Chimes play with `pw-play`, `paplay` or `aplay` on Linux, `afplay` on macOS and PowerShell on Windows (WAV only). Notification and sound failures show in the status line.

## Adding a format

Each format implements `source.Adapter` (`internal/source/source.go`): `Check(ctx, url)` returns the page's name, indicator, description, affected components and incidents, or an error, and `Detect(ctx, url)` returns nil only when the URL is a page in that format (for `saastatus-kind`). Add a file in `internal/source/` and register it in `newAdapters`.

## Releasing

Pushing a `v*` tag runs `.github/workflows/release.yml`, which uses [GoReleaser](https://goreleaser.com) (`.goreleaser.yaml`) to publish a GitHub Release. The release has Linux, macOS and Windows builds for amd64 and arm64, a `checksums.txt` file, and release notes grouped by Conventional Commit type.

```sh
goreleaser release --snapshot --clean   # local dry run into dist/
git tag -a v0.1.0 -m "v0.1.0" && git push origin v0.1.0
```

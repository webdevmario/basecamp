# basecamp

A developer environment inventory, health dashboard, and setup playbook generator for macOS.

It scans dotfiles, runtimes (nvm, pyenv, uv, rbenv, Go, Rust, Bun,
Deno), global packages, fonts, macOS defaults, SSH keys and background services, then shows what
is outdated or likely left over, keeps your notes per item, and writes a bash script that would
set up a new Mac the same way.

## Structure

```
basecamp/
├── cli/        # Go: the scanner (basecamp scan) and the server (basecamp serve)
├── web/        # React + Vite dashboard
└── scripts/    # install-service.sh: run it as launchd jobs
```

## Quick start

```bash
cd cli
go build -o basecamp .
./basecamp scan -o ~/.basecamp/scan.json
cd ../web && npm install && npm run build
../cli/basecamp serve -web dist
```

Open http://localhost:3050.

Scans contain an inventory of your machine. They live in `~/.basecamp/`, outside the repo, and
`.gitignore` keeps them out of commits.

## Run it all the time (launchd)

```bash
scripts/install-service.sh
```

This builds the CLI and the dashboard into `~/.basecamp/app` and installs three launchd jobs:

| Job | What it does |
|---|---|
| `com.basecamp` | `basecamp serve` on port 3050, restarted if it stops |
| `com.basecamp-scan` | `basecamp scan` at login and every hour, into `~/.basecamp/scan.json` |
| `com.basecamp-jobs` | `basecamp jobs` at login and every 15 minutes, into `~/.basecamp/jobs.json`; notifies when a job turns red or something on the Mac changed |

The server only answers tailnet (Tailscale) and localhost clients. Re-run the script after pulling
changes; `scripts/install-service.sh --remove` uninstalls (your data in `~/.basecamp` stays).

macOS asks again for folder access after each install, because every build has a new signature. If you have a
code signing certificate (Xcode makes a free one), put its name in `~/.basecamp/signing-identity`, exactly as
`security find-identity -v -p codesigning` shows it between the quotes, and the script signs each build with it.

## Develop

```bash
cd web && npm run dev
```

Vite proxies `/scan.json` and `/api` to `basecamp serve` on port 3050, so the dev page shows the
live scan and notes.

## CLI

| Command | Description |
|---|---|
| `basecamp scan` | Full environment scan, JSON to stdout |
| `basecamp scan -pretty` | Pretty-printed JSON |
| `basecamp scan -o file.json` | Write to a file (atomically) |
| `basecamp serve` | Serve the dashboard and API (`-addr :3050`, `-web dir`, `-data ~/.basecamp`) |
| `basecamp dotfiles status` | Which configs are in sync, changed since the last save, or not saved yet |
| `basecamp dotfiles diff [name]` | What changed since the last save |
| `basecamp dotfiles save [--push]` | Copy changed configs into the private repo and commit |
| `basecamp dotfiles restore [--apply]` | Copy saved configs back (dry run without `--apply`) |
| `basecamp dotfiles schedule` | Save and push every night at 03:00 (launchd) |
| `basecamp projects [-pretty]` | Check the git repos in your project folders (see Projects below) |
| `basecamp board [-pretty]` | Group your projects by whose move is next, from your own notes (see Board below) |
| `basecamp jobs` | Check scheduled jobs and backups into `~/.basecamp/jobs.json` ([docs/jobs.md](docs/jobs.md)), and note what changed on the Mac and which devices are on the network (see Changes and Devices below) |

## Server API

| Route | Description |
|---|---|
| `GET /scan.json` | The latest scan |
| `POST /api/scan` | Scan now, save it, return it (the dashboard's Run scan button). Needs an `X-Basecamp` header |
| `GET /api/health` | `{"ok": true, "scanUpdated": ...}` |
| `GET` / `PATCH` / `PUT /api/notes` | Per-item notes, stored in `~/.basecamp/notes.json`. `PATCH` merges the notes sent (an empty note deletes it); `PUT` replaces them all |
| `GET /api/dotfiles` | Status of every saved config, with diffs |
| `POST /api/dotfiles/save` | Save changed configs, commit and push (needs an `X-Basecamp` header) |
| `GET /jobs.json` | The latest jobs report (Jobs tab) |
| `GET /api/projects` | The Projects page: every repo, checked live (about a second) |
| `POST /api/projects/tidy` | Remove finished branches from one repo (`{"path"}`) or all (`{}`); needs the `X-Basecamp` header |
| `GET /api/board` | The Board page: your notes files and repos, read live (about a second and a half) |
| `GET /api/jobs/status` | One green/red answer for Springboard, CORS open |
| `GET /api/watch` | The Changes page: protections, the changes to review, and what was accepted |
| `POST /api/watch/accept`, `POST /api/watch/undo` | Accept changes, or undo one from the history with its `{"id", "at"}` (both need an `X-Basecamp` header) |
| `GET` / `PATCH /api/devices` | The Devices page. `PATCH` `{"id", "name", "mine"}` names a device or marks it as yours; `{"id", "sameAs"}` says it is another address of one of yours, or with `""` that it isn't (needs an `X-Basecamp` header) |
| `GET /api/push` | The phones that get alerts, and basecamp's secure address |
| `POST /api/push/phones`, `DELETE /api/push/phones/{id}`, `POST /api/push/test` | Add or remove a phone, or send a test to all of them (all need an `X-Basecamp` header) |

## Dashboard

- **Overview** opens by default. Jobs, Projects and Claude backup each show their own status.
  Every page has a direct link, including `/#services`, `/#configs` and `/#playbook`.
- **Inventory** scores the share of scanned items without review flags. Filter by **To review**
  to see outdated, stale, failed and unrecognized states. A loaded launch agent can be idle.
  Only a running state or process ID counts as running. Ports are defaults.
- **Search** matches all words across inventory names, details, runtime packages and notes.
  Jobs, Projects and Configs have their own search fields.
- **Notes** open with the plus or pencil on each row and sync across devices.
- **Runtimes** shows global packages for nvm and pyenv. Choose **Compare versions** to see
  differences and a command to install missing packages.
- **Configs**: what `basecamp dotfiles` keeps saved, with diffs and a Save button.
- **Jobs** (`/#jobs`): every scheduled LaunchAgent, its last run and result, a timeline of the
  night, log tails, and whether each backup is fresh and reaches the offsite image. See
  [docs/jobs.md](docs/jobs.md).
- **Changes** (`/#changes`): startup items and configuration profiles that are new or changed since you
  last accepted them, and FileVault, Gatekeeper, System Integrity Protection or the firewall being turned
  off. Each one says what it does and which settings changed, with the different words highlighted. What
  you accept moves to a history, where you can undo it. You get one notification per change. The first check accepts what is already there. It is
  read-only and doesn't detect or remove malware.
- **Devices** (`/#devices`): everything seen on your home network, with its maker when known and when it
  was first and last seen. Details also shows the name a device gives itself and a link to its own page, if
  it has one. Name the ones you recognize; you get one notification when something new joins, and another
  when a device you haven't named comes back after three hours or more. Details also shows when it was home over the
  last seven days, and which of your devices come and go with it. basecamp keeps 30 days of that, on the Mac only.
  Every 15 minutes it sends one byte to each home address, then reads the Mac's own neighbor list, and asks the
  router and each device for a name and whether it has a web page. It
  can't see what a device does or block it. Makers come from the public IEEE list (5.4 MB, downloaded
  whole every 90 days), so no address leaves the Mac. macOS has to allow basecamp under System Settings >
  Privacy & Security > Local Network. A device of yours that comes back under another address joins its row
  when it gives the same name, unless both stay connected or the name is a common one like "iPhone". For the
  others, choose the device in Details. Details also lists a device's addresses, to separate a wrong match.
- **Phone alerts** (`/#alerts`): the notification about a new device, on your phone too. Phones only take alerts from an
  https address, for example from `tailscale serve`; put it in `~/.basecamp/push-config.json` as
  `{"address": "https://..."}`. An iPhone or iPad also needs basecamp on its Home Screen. Alerts are encrypted and go
  through Apple's or Google's push service, which sees when one is sent and to which phone, not what it says.
- **Projects** (`/#projects`): every git repo in your project folders, and the work in it that
  exists only on this Mac: uncommitted changes (in the checkout or any worktree), commits on no
  remote, repos with no remote, folders not in git. **Tidy up** removes what finished work left behind: branches
  whose every commit is on the default branch or a remote, and worktrees whose folder is gone. It never touches
  files, stashes, remotes or a branch that is checked out. The rest comes as terminal commands. The check is
  offline: basecamp never fetches or commits. Say where the repos are in
  `~/.basecamp/projects-config.json`:

  ```json
  { "roots": ["~/Developer"], "ignore": ["old-experiment"], "localOnly": ["private-notes"] }
  ```

  `localOnly` folders are kept off any remote on purpose, so having no remote (or not being in
  git) is noted but not flagged. Without
  the file it looks in `~/Developer`, `~/Projects`, `~/code` and `~/src`.
- **Board** (`/#board`): every project grouped by whose move is next: Waiting on you, Ready for
  Claude, Try it and report, Nothing pending. It reads your own markdown notes and never writes to
  them. Cards also show open pull requests, uncommitted files, and notes that are a week or more
  older than the repo's last commit. Say where the notes are in `~/.basecamp/board-config.json`:

  ```json
  { "board": "~/notes/BOARD.md", "review": "~/notes/REVIEW.md" }
  ```

  The board is any markdown table with a Project (or Thing) column. The others are found by name:

  ```markdown
  | Project | Move | Do next | Notes live in | Next / pending | Touched |
  |---|---|---|---|---|---|
  | app | Me, REVIEW A | Pick a colour | CLAUDE.md | Live. Next: pick a colour. | 12-21 |
  ```

  **Move** is `Claude`, `Try`, `None`, or your name for "waiting on you". `REVIEW A` links the row to
  that entry in the review file, and `private` keeps the details of both off the page. The optional
  review file has one `## A. Title (what's asked)` heading per decision, most urgent first; "5 min",
  "yes/no" or "by Dec 31" in the brackets becomes a label. Open pull requests come from the `gh`
  CLI, when it's installed and signed in, at most every 5 minutes.
- **Setup playbook**: a bash script that reinstalls your Homebrew packages (from the saved Brewfile), macOS
  defaults and runtimes. Copy it or download it as a `.sh`.

## Configs (dotfiles)

basecamp keeps copies of your configs in a **private** git repo cloned at
`~/.basecamp/dotfiles` (override with `BASECAMP_DOTFILES_DIR`): shell rc files,
git and SSH config, Zed settings and tasks, the gh and Claude Code config and a generated `Brewfile`, plus macOS
and app settings. The list lives in
`cli/dotfiles.go`; the settings in `cli/dotfiles_prefs.go`.

macOS settings (Dock and its apps, hot corners, Finder, keyboard, trackpad, mouse,
text replacements, keyboard shortcuts, screenshots, menu bar, Stage Manager) and app
settings (Loop, CleanShot X, TablePlus, Transmit, Rex) are saved as scripts of
`defaults write` lines: `macos/defaults.sh` and `apps/<app>.sh`. Running one sets
those keys and leaves everything else alone, so licenses and sign-ins already on the
new Mac survive. Window positions, update checks, dates, binary blobs and any key
named like a license, token or account are left out. Rex's `init.lua` is saved
as a file. Sandboxed apps (Amphetamine, Klack, Antinote) aren't:
macOS keeps their settings where a nightly job can't read them.

- Contents never go into this repo; only into the private one.
- A file with anything that looks like a secret (tokens, `_authToken`, private keys,
  `FOO_PASSWORD=...`) is refused, not stripped, and the save says which line and why.
  Add `basecamp:allow` to a line that is a false positive. SSH keys, `known_hosts`,
  `gh/hosts.yml`, `.netrc` and similar are never copied.
- Files are copied, not symlinked, so apps that rewrite their configs keep working.

```bash
basecamp dotfiles init git@github.com:<you>/dotfiles.git   # once
basecamp dotfiles save --push
```

On a new Mac: `basecamp dotfiles init <url>`, then `basecamp dotfiles restore --apply`
(anything replaced is backed up to `~/.basecamp/backups/`), then the `brew bundle`,
`code --install-extension` and `bash macos/defaults.sh` / `bash apps/<app>.sh` lines it
prints. Log out and back in after the macOS settings.

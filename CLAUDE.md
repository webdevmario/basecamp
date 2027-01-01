# basecamp: notes for Claude sessions

Mac inventory and health dashboard for Mario's Mac mini: a Go CLI scans the machine (dotfiles,
runtimes, global packages, fonts, macOS defaults, SSH keys, services) into JSON, and a
React + Vite dashboard shows it with health scores, per-item notes and a setup playbook. It also
checks scheduled jobs and backups (Jobs tab) and keeps configs in a private repo (Configs tab).

**The GitHub repo is public.** Never commit a scan, the compiled binary, or anything read from this
Mac (paths, hostnames, keys, dotfile contents).

## Layout

- `cli/`: Go, no dependencies. `main.go` (commands), `scan_*.go` (one scanner per category, each
  returns a `Category`), `types.go` (JSON shape), `helpers.go` (`run`, `runLines`, file helpers),
  `serve.go` (HTTP server). Jobs: `scan_jobs.go` (plists, launchctl, logs, snapshots, status
  rules), `jobs_cmd.go` (`basecamp jobs`, notify-once state), `jobs_http.go` (routes). Projects: `scan_projects.go` (`basecamp projects`; read-only git with `GIT_OPTIONAL_LOCKS=0`, never fetches),
  `projects_tidy.go` (what Tidy up may remove) and `projects_http.go` (`/api/projects`). Board:
  `scan_board.go` (`basecamp board`, `GET /api/board`; format in its header comment and the README).
  Changes: `watch.go` (the check, run at the start of `basecamp jobs`), `watch_explain.go` (what an item does, and which of its settings changed) and `watch_http.go` (`/api/watch`).
  Devices: `devices.go` (the check, run right after it), `devices_neighbors.go` (`basecamp wake`, and reading what `arp -an` prints), `devices_makers.go` (the public lists of makers), `devices_lookup.go` (the name each device gives, and whether it has a web page),
  `devices_same.go` (joining the addresses one device uses), `devices_extender.go` (telling apart the devices behind a Wi-Fi extender), `devices_router.go` (each device's network, read from the router's page), `devices_history.go` (when each device was home, what it comes and goes with, and the alert when an unnamed one returns), `devices_http.go` (`/api/devices`).
  Phone alerts: `push.go` (web push with the standard library: signing, encryption, sending), `push_store.go` (the phones, and the alerts waiting to be sent), `push_http.go` (`/api/push`).
- `web/`: React 19 + Vite. `App.jsx` (shell, sidebar, category pages), `components.jsx` (PageHead, Section, Badge,
  Alert, Modal, ScoreRing, icons, `clickable`), `health.js` (scores and observations),
  `playbook.js` (bash setup script), `notes.js` (per-item notes, saved through `/api/notes`),
  `VersionDetail.jsx` (nvm/pyenv versions compared), `NoteModal.jsx`, `JobsView.jsx` (Jobs tab), `ProjectsView.jsx` (Projects page), `ProjectDetail.jsx` (an open row), `TidyDialog.jsx` and `projectTidy.js` (Tidy up), `ClaudeView.jsx` (Claude pages) and `claudeGroups.js` (what they list), `ChangesView.jsx` (Changes page) and `changeText.js` (its words and the word diff), `DevicesView.jsx` (Devices page) and `DeviceHistory.jsx` (its week of bars),
  `PhoneAlerts.jsx` and `push.js` (Phone alerts page, `/#alerts`; `web/public/sw.js` shows the alerts on the phone),
  `BoardView.jsx` (Board page), `markdown.jsx` (the little markdown it shows; React elements, never HTML).
- Claude: `scan_claude.go` (`basecamp claude`, `GET /api/claude`: skills, hooks, plugins, MCP servers,
  scheduled tasks, settings, learned preferences, auto memory, each with its backup state) and
  `dotfiles_claude.go` (the Claude part of the backup manifest, group "Claude"). Optional
  `~/.basecamp/claude-config.json` (`learningQueue` markdown path, `links`) stays on the Mac.
- `cli/dotfiles.go` lists the config files saved; `cli/dotfiles_prefs.go` the macOS and app
  settings, generated as `defaults write` scripts (`macos/defaults.sh`, `apps/<app>.sh`) by
  reading `defaults export` with a small XML plist reader.
- `docs/jobs.md`: how job status is decided, the status file convention, `jobs-config.json`.
- `scripts/install-service.sh`: builds and installs the launchd jobs. The CLI goes in a small app,
  `~/.basecamp/app/basecamp.app`, so System Settings shows its name and icon (`scripts/AppIcon.icns`, made from
  `web/public/favicon.svg`); `~/.basecamp/app/basecamp` links to the binary inside.
- `notifier/`: the "Mac mini" notifier app (Swift, `install.sh` builds it into `~/Applications`).
  Notifications with its own icon and a picture per project (`render.swift`) instead of Script
  Editor's. `jobs_cmd.go` sends through it with the Submarine sound (Mario's pick, 2026-12-04) and
  falls back to `osascript` when it isn't installed. borrowd uses it too. The first notification
  after a new bundle id asks for permission; running the binary from outside an app bundle or from
  /tmp is refused without a prompt.

## Running

- Live on port 3050 (the full address is on the Springboard tile "basecamp").
- launchd `com.basecamp`: `basecamp serve` on :3050, KeepAlive. Serves `~/.basecamp/app/web`,
  `GET /scan.json` from `~/.basecamp/scan.json`, `POST /api/scan` (rescan now; needs the
  `X-Basecamp` header, like the dotfiles save), `GET /api/health`.
- launchd `com.basecamp-scan`: `basecamp scan -o ~/.basecamp/scan.json` at load and every hour.
- launchd `com.basecamp-jobs`: `basecamp jobs -launchd` at load and every 15 min into
  `~/.basecamp/jobs.json`; one macOS notification per new failure (state in `jobs-state.json`).
  Backup folders and the offsite job are configured in `~/.basecamp/jobs-config.json` (local only).
  `GET /jobs.json` feeds the Jobs tab (`/#jobs`); `GET /api/jobs/status` feeds Springboard's Jobs tile.
  The same run first checks what changed on this Mac (`watch.go`): startup files, configuration profiles,
  and FileVault, Gatekeeper, SIP or the firewall going from on to off. One notification per change. The
  check writes `watch.json`, the server writes `watch-accepted.json` (the first check creates it).
  Then it lists the devices on the home network. The check writes `devices.json`, the server writes
  `devices-named.json` (names, and which are Mario's), and `makers-all.csv` is the three downloaded lists of makers in one file.
  Check now on the Devices page (`POST /api/devices/check`) has launchd start this same job, then waits for
  `devices.json` to be saved, because the server can't read the neighbor list itself (see Gotchas).
- Phone alerts go straight from basecamp to Apple's and Google's push services, encrypted, so they see when an alert
  is sent and to which phone, never what it says. A new device's notification goes to the Mac and to every phone;
  one that can't be sent is tried again every 15 minutes for a day. `~/.basecamp/push.json` holds the private key,
  the phones and the waiting alerts (0600). Phones need https: `tailscale serve` (tailnet only) gives basecamp its secure address,
  and `~/.basecamp/push-config.json` (`{"address": "https://..."}`) tells the page what it is. Both stay on the Mac.
- `GET /api/claude` feeds the Claude page (`/#claude`), read live (about 0.4 s).
- Logs: `~/.basecamp/logs/<label>.log`.
- Tailnet only: `tailnetOnly()` in `serve.go` answers 100.64.0.0/10, fd7a:115c:a1e0::/48 and loopback;
  anything else (home LAN) gets 403. Keep it: config diffs will be served here. Never use Funnel.
- New API areas plug in as `registerXRoutes(mux, ...)` in their own `cli/*_http.go`, one line in `runServe`.
- Deploy: `scripts/install-service.sh` from any checkout. It builds the CLI and `web/dist`, copies
  them to `~/.basecamp/app` (so removing a worktree never breaks the service) and reloads both jobs.
  `--remove` uninstalls and keeps `~/.basecamp`.
- Dev: `cd cli && go build -o basecamp . && ./basecamp scan --pretty`; `cd web && npm run dev`.
- Checks: `cd web && npm run validate && npm run build` (web and Go, see Code standards).

## Code standards

Rules: `~/Documents/claude/projects/code-standards/core.md`. `cd web && npm run validate` runs lint (Oxlint, shared rules),
formatting (Prettier, 110 characters) and tests for the web app, then `gofmt`, `go vet`, staticcheck and the tests for the CLI.
It passes before every commit, and GitHub runs it plus both builds on every PR. `npm run format` and `gofmt -w` fix formatting.

A page that shows a report loads it with `useReport` (`web/src/useReport.js`): a failed check keeps the last good report on
screen and says so. Notes that don't load say so too, and what's written meanwhile is added on the next load (`withLocalNotes`).

## Gotchas

- launchd jobs get a bare environment. Both plists source `~/.nvm/nvm.sh` and set PATH (Homebrew,
  `/usr/local/bin`) and `SHELL`, or the scan misses nvm Node and brew.
- Every launchd job starts through `/bin/bash`, never the basecamp binary itself. Without a
  certificate the binary is ad-hoc signed, and launchd remembers the signature of a program it starts directly, so after a
  rebuild such a job stops spawning (exit 78, "spawn failed"). That hit `com.basecamp-dotfiles`
  from 2026-12-07 to 12-09 (fixed in PR #13). `install-service.sh` does not rewrite the dotfiles
  job: after changing `nightlyPlist`, run `~/.basecamp/app/basecamp dotfiles schedule --at 03:00`.
- macOS gives a signed basecamp an empty neighbor list, with no error, even with the Local Network permission
  on, and `arp -an` prints nothing when basecamp starts it. Go's unsigned builds (signature name `a.out`) do get
  the list, so a test build proves nothing (all seen 2026-12-29). `arp -an` works when the job's own shell
  starts it, so `com.basecamp-jobs` runs `basecamp wake`, then `arp -an` and `arp -anl`, and hands it all to
  `basecamp jobs -neighbors`. That has to finish before the job's `exec`: with `exec … < <(arp -an)` the list
  was empty again. Without that flag the devices aren't checked. Sending (`wake`) still needs the
  permission. An empty list counts as "not allowed", never as "no devices".
- The Mac is on Ethernet and Wi-Fi, and the wake-up packets go out on one of them. The other keeps listing a device that
  left, so on 2026-12-30 an iPad that moved behind the extender counted as two devices and alerted. `arp -anl` marks
  such entries "expired", and the check leaves them out. Go by its first column, Expire(O): Expire(I) is shared by every
  device behind an extender.
- A Wi-Fi extender can answer for every device behind it with one hardware address of its own. Three or more home
  addresses on one hardware address count as an extender (it is remembered in `devices.json`), and the devices
  behind it are listed by home address, with no hardware address or maker. A device that moves behind the extender
  keeps its entry and name if its home address stays the same (seen there within a week). The other way round it
  goes by its own hardware address and gets a new entry: matching by home address
  there put names on the wrong device. The name it gives can still join the two (next point). Known limits: behind the extender, a stranger that gets a known device's
  home address passes for it; a device that joins in the very check that first recognizes an extender isn't
  announced; an extender's second hardware address looks like one new device until three devices use it; and one
  device with three home addresses counts as an extender for good.
- One device, several addresses: `devices.json` keeps an entry per address, and `owner()` (`devices_same.go`) says which
  device it belongs to. The report groups them, so nothing is merged and separating gives back what was there. The
  user's choice (`sameAs` in `devices-named.json`) beats the check's (`sameAs` in `devices.json`). The check joins only
  on the name a device gives, only to one marked as Mario's, never on common names. While both addresses are connected
  the alert waits, because the Mac keeps an old address in its list for 20 minutes; after 25 minutes together they are two
  devices and it alerts. Known limits: a visitor's device with the same name passes for his while his is away, and an
  extender address that joined passes for that device if something else gets it later.
- Test programs that touch the network each add their own entry to System Settings > Local Network. Test with
  the installed basecamp instead.
- Without a certificate, every install changes the binary's signature, so macOS asks again whether basecamp may read `~/Documents`
  ("Failed to match existing code requirement" in tccd's log). While that window waits, other programs that open
  something in `~/Documents` can hang too, with their ports open but no answer (seen twice on 2026-12-29).
  Restarting basecamp doesn't clear it; someone has to answer on the Mac's screen. So after a deploy, open
  `/#board` and `/#projects` while Mario is at the Mac, and check that the other apps still answer.
  `install-service.sh` signs with the certificate named in `~/.basecamp/signing-identity` (on the Mac only; the
  name is personal, so never in this repo). It builds and signs before it stops the jobs, so a failure leaves
  the old copy running.
- A phone that just turned alerts on can be refused as unknown (404 or 410) for a moment (Google's service, seen
  2026-12-29). For its first 10 minutes that means try again; after that the phone is marked as stopped (`phoneGone`).
- An iPhone or iPad only takes alerts for a page added to its Home Screen.
- Real device names and addresses never go in this repo; the tests use made-up ones (`00:00:5e:...`).
- `run()` in `helpers.go` kills any command after 60s (`commandTimeout`), so a hung tool (an
  `osascript` permission prompt) leaves that category short instead of hanging the scan.
- Notes live in `~/.basecamp/notes.json` (`notes_http.go`). The page saves one note at a time with
  `PATCH /api/notes` (merged on the server, empty deletes), so devices don't overwrite each other;
  a corrupt file is moved to `notes.json.bad`. `useNotes()` in `web/src/notes.js`
  moves a browser's old localStorage notes up on first load, and falls back to localStorage
  when no server answers.
- The dashboard is served over plain http, so `navigator.clipboard` may be missing or refuse;
  copy buttons need the textarea fallback (see `PlaybookActions` in `components.jsx`).
- The Claude app's browser pane blocks scripts from the tailnet host; preview at
  http://localhost:3050 instead.
- `-launchd` makes `basecamp jobs` skip `~/Documents` and iCloud Drive (privacy prompts would
  hang it); it finds snapshots from the paths the job's log names. Run it by hand to read folders.
- Global Packages lists npm globals for the current (default) nvm Node only, plus pip (skipped for
  Apple's `/usr/bin/pip3` and with pyenv) and cargo. npm and corepack are left out because they ship
  with Node. An empty tab can be accurate: on 2026-11-24 the manual and launchd scans both found none.
- Settings scripts: system domains use hand-picked keys (they also hold caches and recents);
  app domains keep every key except noise (`prefsNoise`: window frames, Sparkle, analytics,
  dates) and anything named like a secret (`prefsSecretKey`, applied even to picked keys).
  Data and date values are always dropped, and so are nested `*mod-date` keys (the Dock
  rewrites them, which would mean a commit every night). Scripts write key by key, never
  `defaults import`, so licenses on the target Mac survive. Sandboxed apps' containers are
  off limits to a launchd job (privacy prompt), so Amphetamine, Klack and Antinote aren't saved.
- Status values the UI understands: `active`, `current`, `running` (good), `outdated`, `stale`
  (count as issues and lower the score).

- Board page: the notes files are the only copy of the data, so basecamp only reads them. Never put a
  row, a name or a path from them in this repo, its tests or a PR. Rows marked `private` have their
  details dropped in Go, before the API answers. Open PRs (`gh search prs`, cached 5 minutes) are the
  page's one network call; everything else is offline.
- Dialogs open from inside `.page`. Animate a page with opacity only: a transform would pin a `position: fixed`
  dialog to the page, not the window.

## Design and usability rules (2026-12-11 usability pass)

Design: `~/Documents/claude/projects/design-md/core.md` + `styles/practical.md`, **dark mode only**
(Mario picked practical on 2026-12-11). The tokens are at the top of `web/src/styles.css`.

- Colours: only the practical semantic tokens (`--text-strong`, `--text-weak`, `--stroke-weak`,
  `--fill-success-weak`, `--background-raised` ...). The accent (`--text-brand`, `--fill-brand-strong`,
  #A3B2FF) is only for things you can tap and the selected nav item; badges and headings stay neutral.
- Status always has an icon as well as a colour: `<Badge tone>` (success, warning, error,
  information, neutral) adds the tone's Lucide icon; status lines use `<Alert tone>`.
- Icons are Lucide outline (`lucide-react`), `ICON` / `ICON_SM` in `components.jsx`. Category icons
  are mapped by id in `CategoryIcon`; the emoji in scan.json are ignored.
- Type: Inter 400/600, `--font-mono` (ui-monospace) for names and paths. The scale is core's with the
  x1.125 ratio: `--text-tiny` 14, `--text-small` 16 (default), `--text-body` 18 (button labels),
  `--text-h4` 20, `--text-h2` 28 (page titles). Nothing under 14px, including the score ring's number
  (HTML text over the SVG, so it can't shrink).
- Size everything in rem, never px, so it grows with the root: 16px on phones and laptops, 17px
  from 1280px wide, 18px from 1600px. Only hairlines stay px.
- One layout for every screen (2026-12-29, Mario: "some screens lock into middle and some don't"): `.page` sets the
  width (96rem, centred) and no page overrides it. Every page starts with `<PageHead>`: title, one short line
  ("Checked 5 min ago · ..."), buttons on the right (under the title on phones, or when they don't fit).
  Groups are `<Section>`: heading and count above one card, 32px between groups. Lists with the same parts in
  every row get columns with a header row (`.dev-grid`), not stacked lines.
- Every target is at least 48px (`--tap`). Buttons: `.btn` (secondary), `.btn-primary` (one per
  screen at most), `.btn-tertiary`; all get `.interactive` for the hover and press state layers.
  Focus rings come from `:focus-visible` in `styles.css`; don't remove outlines.
- Rows that open something (jobs, configs, runtimes with several versions) spread `clickable()` from
  `components.jsx`, so Enter and Space work and they can be tabbed to. Buttons inside them stop
  propagation.
- Board cards are all one height (name, two lines, status line) so rows line up across the columns;
  Mario wants things to look even. A card shows one badge and counts the rest (`cardBadges` order).
- Dialogs use `<Modal>` (`side` makes it a panel on the right): Escape, the scrim and the X close it, Tab stays inside, focus goes back to
  the opener. Labels sit above fields with the hint between; no placeholder text.
- Nothing moves after a tap: busy buttons keep their label with `aria-busy` (dimmed, icon spins); a
  label that changes reserves the longer width (Copy script/Copied).
- Nothing moves while a page loads (Mario, 2026-12-30). The menu and the page's title are there from the first moment
  and stay put. (A category's title comes with the scan, which names it.) What loads fades in where it stays, and nothing visible may sit below something whose height isn't
  known yet: leave it out until it is. A new page passes `loading` to `<PageHead>` for its first load (its buttons
  wait, without losing their space) and gives `sub` a line from the start. A report that takes over about 0.2 s shows
  `<Skeleton>`, shaped like the page, with a slow pulse (never a sweep, and still with reduced motion). Reports live in `App.jsx`, so coming back to a page shows the last one.
- No disabled buttons: hide an action that can't run (Configs' Save when nothing changed) and say why.
- Copy: sentence case, verb + noun labels (Run scan, Save note, Reload jobs), errors say what to do.
  Category names come from the Go scanners (`Label:`), also in sentence case.
- Phones (under 768px): top bar plus the sidebar as a drawer (Escape closes it); table headers hidden,
  rows restack (`.item-grid`, `.file-grid`, `.job-grid`, `.pkg-grid` areas); dialogs are bottom sheets.
- Check with the audit: `node ~/Documents/claude/projects/design-md/tools/ui-audit.cjs <url> --steps
  <steps>`. The 2026-12-11 walkthrough covers every screen; only the Configs checkbox (26px, inside a
  48px label) is flagged, by design.

## Open work (as of 2027-01-01)

- **Device history** (live 2027-01-01, PRs 65 and 67): for a device nobody could
  identify. Each check notes who is home (`stays` in `devices.json`, 30 days; the page shows 7). Details shows a bar per day, and
  which of Mario's devices come and go with it, or take turns with it: that is what a device does when it moves between the
  router and the extender and its two addresses aren't joined. Shown from two matches and two thirds of the moves. An unnamed
  device that was gone for 3 hours alerts again when it returns. Time without checks never counts as being gone.
  A device that wasn't home in the days shown gets one line, "Last here ...", instead of a chart (Mario found the first day confusing).
- **Tidy up on the Projects page** (live 2027-01-01, PR 63): Mario asked for a button instead
  of commands to copy. It removes local branches whose every commit is on the default branch or a remote, and git's memory of
  worktrees whose folder is gone, unless one of those holds commits that are on no branch (then it needs attention). The server works out what goes, never the page, and logs each branch with its commit. Worktree
  folders stay: a new session's branch has no commits yet, so it looks merged, and removing a folder deletes its ignored files
  (`.env`, local data). So a repo with only those counts as All saved. An open row leads with what to do and folds branch names,
  worktrees and commands. Notes moved from the row into it; no note had been written by then.
- **The router's name for a device** (live 2027-01-01, PR 63): shown when the device gives none, also for one that already left. The router
  guesses some of them, so it is never used to join addresses.
- **Claude page in three steps** (live 2026-12-31, PR 62): Mario found the one long page overwhelming.
  Now `/#claude` lists the groups, `/#claude/<group>` is one group, and an item opens in the side panel. Chosen over
  tabs (never the whole setup at once), cards (long on phones) and lists that unfold in place (they push the rest down).
  Rows show the first sentence only, and a backup badge only when something isn't saved. The groups are in `claudeGroups.js`.
- **Custom and default skills** (live 2026-12-30, PR 59): the Claude page lists the skills Mario made or added under
  Custom, and folds Anthropic's to one line. claude.ai's `manifest.json`, beside the synced skills, says whose each one is
  (`source`); one it doesn't list counts as custom, and a list that can't be read shows a warning. Everything else on the
  page is something he added, so it has no label.
- **Steady loading** (live 2026-12-30, PR 54): something moved on every page while it loaded; now
  nothing does, measured in Chromium at phone, tablet and desktop widths with slowed-down reports. The slow reports themselves are as slow
  as before (Configs about 5 s, Projects and Board just under 2 s). The placeholders pulse slowly while they wait
  (Mario picked it over a shimmer, 2026-12-30).
- **iTerm and Ghostty removed** (live 2026-12-30, PR 55): Mario uses Rex now, so their entries in the config backup
  and the font check are gone, and Zed's `tasks.json` is saved. His old settings are in the private dotfiles repo
  under `archive/iterm2` and `archive/ghostty`.
- **VS Code removed** (live 2026-12-30, PR 51): Mario stopped using it, so the scan category, its part of the
  setup playbook and its entries in the config backup are gone. Zed settings are still saved. His old settings and workspaces are in the
  private dotfiles repo under `archive/vscode`.
- **Phone alerts, step 1** (live 2026-12-30, PR 46): new devices only, with a test button. Set up on its own
  page under Settings and backup, not inside Devices: it is one setting for all of basecamp (Mario, 2026-12-30). The secure address is `tailscale serve` on port 8466 (tailnet only). A real alert went through
  Google's service to a test browser, and Mario's iPhone is signed up and works (2026-12-30). After a week of use, if he wants more: failed jobs and changes on this Mac, then other apps (Borrowd)
  sending through basecamp.
- **One row per device** (live 2026-12-30, PR 49): a device that comes back under another address
  joins its row by name, or Mario picks it in Details ("Is it one you already have?"). See Gotchas.
- **One layout for every screen** (live 2026-12-29, PR 37): Mario kept the `practical` look and asked
  for consistency instead of a new style. Same width and header everywhere, Devices split into New, To check and
  Yours with columns. The list shows only name, status with network, and home address;
  the hardware address, first seen and maker are in Details. A device named or marked as yours
  moves to Yours right away, the extender shows only as a quiet network line, and the list can be sorted (Mario, 2026-12-29).
- **Network and frequency** (2026-12-29, branch `claude/devices-network`): under On now, each device says which Wi-Fi
  network and frequency it is on, or Wired. It comes from the AT&T router's own device page (`/cgi-bin/devices.ha`, no
  sign-in, read-only), matched by hardware address; another router answers 404 and nothing is shown. Devices behind the
  extender say "Wi-Fi extender" with no frequency, because their hardware address is hidden.
- **Maker only in Details** (Mario, 2026-12-29): the list shows it only as the name of a device nobody has named yet.
- **Device details** (live 2026-12-29, PR 39): each row's button opens Details, with the name the device gives
  itself (its own Bonjour answer first, then the router's), the maker from the IEEE's lists for small makers too,
  and a link to the device's own page. The lookups work from the signed basecamp under launchd (checked live).
- **App icon and permissions** (done 2026-12-29, PRs 32 and 33, live): basecamp is signed and installed as a
  small app, so System Settings shows one entry with its icon, and a reinstall doesn't ask for Documents or
  Local Network again (checked with two different builds). The certificate runs out in November 2027; expect to renew it
  and answer the windows once more then.
- **Devices page** (live 2026-12-29, PR 29; the way it reads the list changed in PR 30 and again in PR 33): the
  background check fills in `/#devices` every 15 minutes. Next: Mario names the devices and marks which are
  his. PR 35 (live 2026-12-29) added the Check now button, and lists devices
  behind a Wi-Fi extender one by one (they were folded into a single unnamed device).
- **Changes page, easier to judge** (2026-12-30, branch `claude/changes-clear`): accepted items clear right away and move to a
  history with Undo per item (`history` in `watch-accepted.json`, last 100). Each row says what the item does and shows the
  changed settings as a diff. Settings are saved with secrets masked; environment variables show only a few known-safe ones
  (`plainEnv`), and a hidden value keeps a hash, on the Mac only, so a change is still noticed. The fingerprint didn't change,
  so nothing had to be reviewed again. Items accepted earlier get their settings added while they are still the same.
- **Changes page** (live 2026-12-29, PR 27): notices new or changed startup files, new or changed
  configuration profiles, and a protection turned off; Mario accepts what he recognizes at `/#changes`.
  Read-only, and not a malware scanner. Not noticed, by design or for lack of admin rights: a script whose
  contents change but whose command doesn't, login and background items (`sfltool dumpbtm` needs sudo),
  schedule changes, removals. A check that fails shows on the page only. Commands are saved with
  secret-looking values masked by name, and both files are 0600.
- **GitHub's check** (2026-12-29): runs on Linux now. On `macos-latest` it failed 16 times in December without
  starting ("not acquired by Runner", no free Mac), each with an email to Mario. The tests that need `plutil` skip
  on Linux, so `npm run validate` on the Mac before every commit is what covers them.
- **Code standards** (2026-12-24, branch `claude/standards`): formatting, lint, GitHub checks and the failure fixes above, in one
  PR. Dependencies are up to date (2026-12-24). Still lint warnings: five big page components, and a few React refactoring hints.

000000. **Board page** (2026-12-23, branch `claude/board-page`): projects by whose move is next, read from
        Mario's notes hub. The hub's board has Move and Do next columns for it, and
        `~/.basecamp/board-config.json` is in place on the Mac. After merge: deploy with
        `scripts/install-service.sh`, then check `/#board` on the live page. Next: Mario refines the
        design with ChatGPT. Not built: editing or moving cards from the page.

00000. **Claude page and Claude backup** (PR #17, merged and deployed 2026-12-13, live bundle
       index-DlQrlr3V.js; first save dotfiles b52d130): the nightly save also takes
       `~/.claude/skills` (not `synced/`, which claude.ai restores), `~/.claude/hooks`,
       `~/.claude/scheduled-tasks`, `keybindings.json`, each project's `~/.claude/projects/*/memory/`,
       the MCP servers from `~/.claude.json` (generated `claude/mcp-servers.json`; restore prints a
       `claude mcp add-json` line per server) and the desktop app's `claude_desktop_config.json`.
       Dir entries take a `Keep` builder. The Claude page shows it all with a backup badge per item.
       **Memory skip** (2026-12-13, branch `claude/memory-skip`): `memorySkip` in
       `~/.basecamp/claude-config.json` keeps named projects' auto memory off the backup (Mario's
       Mac skips `financial-insider`, whose memory held finance notes). After merge and deploy, the
       24 files saved in b52d130 still need `git rm -r` from `~/.basecamp/dotfiles/claude/memory/`
       (save never deletes); doing it before deploy would let the old binary save them again.
       Older dotfiles commits keep a copy unless the history is rewritten.
       Not covered on purpose: `~/.claude/planning` (private) and the `~/Documents/claude` hub
       (a git repo with no remote). Optional: `learningQueue` and `links` in the same config file.

0000. **Named launchers** (2026-12-12, branch `claude/named-agents`): System Settings' Login Items
      listed every agent that starts `/bin/bash` as "bash". basecamp's jobs now start a symlink to
      bash named after the job (`~/.local/libexec/launchers/basecamp-jobs`, `cli/launcher.go`, the
      `launcher` function in `scripts/install-service.sh`). The Jobs page notes any agent that still
      starts a bare shell; devkit's `name-agents --apply` fixes the rest (devkit PR #3).

000. **Projects page** (2026-12-12, branch `claude/projects-page`): git repos in the project folders
     and the work only on this Mac (uncommitted, unpushed, no remote, not in git) plus tidy-up
     commands. Mario's folders go in `~/.basecamp/projects-config.json` on the Mac, never in this
     public repo. After merge: deploy, write that file, check `/#projects` on the live page.
     Ideas: count it in the health score; a notification when a repo has had uncommitted work for
     a week; an opt-in "Fetch all" button (left out: some remotes are SSH, so a background
     fetch would ask the 1Password SSH agent for every repo).

00. **Usability pass** (2026-12-11, branch `claude/usability-pass`): practical restyle, bug fixes
    (notes merge per key via `PATCH /api/notes`, first Run scan, Escape, setup script loading
    nvm/pyenv/brew, run-count reset, unsent notifications retried), `npm test` (vitest). After merge:
    deploy with `scripts/install-service.sh`, then check the live page at :3050 is the new build.
    Not done, ideas for Mario: a light mode (practical has one), a "Delete note" button (saving an
    empty note deletes it today).


0. **macOS and app settings** (PR #10, merged and deployed 2026-12-05): the nightly save now
   includes `macos/defaults.sh`, `apps/{loop,cleanshot,tableplus,transmit,rex}.sh`, Ghostty's
   config and Rex's `init.lua`; first push was dotfiles commit 3839c4a. Next: run the restore on a
   second Mac (`basecamp dotfiles init <url>`, `restore --apply`, then the printed `bash` lines).

Earlier (as of 2026-11-24, evening):

Everything from the first passes is merged and deployed (PRs #1 to #4): `basecamp serve` on :3050,
hourly scan, Jobs check every 15 minutes, dotfiles saved and pushed at 03:00. The first Jobs scan's
findings are all fixed in the other repos (logs out of `/tmp`, diecast-scout in the offsite image,
Springboard's plist); on 2026-11-24 it reported all 23 jobs fine.

1. **Cleanup the scan points at** (Mario's machine, not code): Node 15/16/18/20/23 under nvm are
   end-of-life, mongodb-community installed but not running, a leftover "VPN by Google One" launch
   agent, a 5.4-year-old SSH key.
2. **`basecamp diff`** (compare two scans) is not built.
3. **Status files:** no job writes one yet (`docs/jobs.md` shows how), so the Jobs tab reads logs.
   Optional; the nightly backups would benefit most.
4. Not verified in a browser: the playbook's "Download .sh" button (the Claude app's pane blocks
   downloads).

UI pass (2026-11-24, branch `claude/ui-pass-b919b3`): bigger rem-based sizing, phone layout, see
the design and usability rules above.

Decided, so don't redo: no Homebrew section (Mario, 2026-11-24: the Homebrew app,
`/Applications/Homebrew.app`, manages and updates packages). The Brewfile stays in the dotfiles
backup and the playbook installs from it. Public history: left as is (2026-11-24, no secrets in it).

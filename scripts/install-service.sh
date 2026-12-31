#!/bin/zsh
# Installs (or reinstalls) basecamp as two launchd jobs, the same way the other
# Mac mini apps run:
#   com.basecamp        `basecamp serve` on port 3050, restarted if it stops
#   com.basecamp-scan   `basecamp scan` every hour (and at load) into ~/.basecamp/scan.json
#   com.basecamp-jobs   `basecamp jobs` every 15 minutes (and at load) into ~/.basecamp/jobs.json,
#                       with a macOS notification when a scheduled job turns red
#
# It builds the CLI and the dashboard from this checkout and copies them to
# ~/.basecamp/app, so the service keeps running when a worktree is removed.
# Re-run it after pulling changes.
#
#   scripts/install-service.sh            # build, install, start
#   scripts/install-service.sh --remove   # stop and uninstall (keeps ~/.basecamp data)
set -eu
PORT=3050
SERVE_LABEL=com.basecamp
SCAN_LABEL=com.basecamp-scan
SCAN_EVERY=3600
JOBS_LABEL=com.basecamp-jobs
JOBS_EVERY=900
ROOT="${0:A:h:h}"
DATA="$HOME/.basecamp"
APP="$DATA/app"
LOGS="$DATA/logs"
SIGN_AS="$DATA/signing-identity"   # one line: a certificate name from `security find-identity -v -p codesigning`
AGENTS="$HOME/Library/LaunchAgents"
DOMAIN="gui/$(id -u)"

stop() {
  launchctl bootout "$DOMAIN/$1" 2>/dev/null || true
  # bootout returns before the old job is gone; bootstrapping too soon fails with "5: Input/output error".
  for i in {1..20}; do
    launchctl print "$DOMAIN/$1" >/dev/null 2>&1 || break
    sleep 0.5
  done
}

start() {
  for i in {1..5}; do
    launchctl bootstrap "$DOMAIN" "$AGENTS/$1.plist" 2>/dev/null && return 0
    (( i == 5 )) && { launchctl bootstrap "$DOMAIN" "$AGENTS/$1.plist"; exit 1; }
    sleep 1
  done
}

stop_all() {
  stop "$SERVE_LABEL"
  stop "$SCAN_LABEL"
  stop "$JOBS_LABEL"
}

if [[ "${1:-}" == "--remove" ]]; then
  stop_all
  rm -f "$AGENTS/$SERVE_LABEL.plist" "$AGENTS/$SCAN_LABEL.plist" "$AGENTS/$JOBS_LABEL.plist"
  echo "Removed $SERVE_LABEL, $SCAN_LABEL and $JOBS_LABEL (data left in $DATA)"
  exit 0
fi

# Build everything next to the live copy first, so a failed build or signature leaves basecamp running.
source "$HOME/.nvm/nvm.sh" >/dev/null
mkdir -p "$APP" "$LOGS"
# The CLI goes in a small app bundle, so System Settings shows basecamp's name and icon in its permission lists.
NEW="$APP/new/basecamp.app"
rm -rf "$APP/new"
mkdir -p "$NEW/Contents/MacOS" "$NEW/Contents/Resources"
(cd "$ROOT/cli" && go build -o "$NEW/Contents/MacOS/basecamp" .)
cp "$ROOT/scripts/AppIcon.icns" "$NEW/Contents/Resources/"   # web/public/favicon.svg with a margin
cat >"$NEW/Contents/Info.plist" <<PL
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>$SERVE_LABEL</string>
  <key>CFBundleName</key><string>basecamp</string>
  <key>CFBundleDisplayName</key><string>basecamp</string>
  <key>CFBundleExecutable</key><string>basecamp</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSUIElement</key><true/>
</dict></plist>
PL
# macOS ties its privacy answers (Documents, Local Network) to the signature. Go's own signature is new
# with every build, so macOS asks again after each install; a certificate and a fixed name stay the same.
if [[ -s "$SIGN_AS" ]]; then
  codesign --force --timestamp=none --sign "$(<"$SIGN_AS")" "$NEW"
else
  codesign --force --sign - "$NEW"
  echo "Not signed with a certificate (no $SIGN_AS), so macOS may ask for folder access again."
fi
(cd "$ROOT/web" && npm ci --no-audit --no-fund --silent && npm run build --silent)
rm -rf "$APP/web.new"
cp -R "$ROOT/web/dist" "$APP/web.new"
rm -f "$APP/web.new/scan.json"   # scans are served from $DATA, never from the build

# Swap it in
stop_all
rm -rf "$APP/basecamp.app"
mv "$NEW" "$APP/basecamp.app"
rmdir "$APP/new"
ln -sfn basecamp.app/Contents/MacOS/basecamp "$APP/basecamp"   # the jobs, and anything else, start it by this path
/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "$APP/basecamp.app"
rm -rf "$APP/web" && mv "$APP/web.new" "$APP/web"

# launchd starts jobs with a bare PATH; give the scanner the same tools a login shell has.
ENV_PATH="/opt/homebrew/bin:/opt/homebrew/sbin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
PRELUDE='source "$HOME/.nvm/nvm.sh" >/dev/null 2&gt;&amp;1; '

# Each job starts bash through a symlink named after it, so System Settings' Login Items lists it
# as "basecamp-jobs" and so on instead of "bash" (same shell, same access; see cli/launcher.go).
LAUNCHERS="$HOME/.local/libexec/launchers"
mkdir -p "$LAUNCHERS"
launcher() { # label -> path of its launcher (plain /bin/bash if the name is taken by something else)
  local link="$LAUNCHERS/${1#com.}"
  if [ -L "$link" ] && [ "$(readlink "$link")" != /bin/bash ]; then echo /bin/bash; return; fi
  [ -L "$link" ] || ln -s /bin/bash "$link"
  echo "$link"
}

plist() { # label, command, extra keys, shell code to run first
  cat >"$AGENTS/$1.plist" <<PL
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>$1</string>
  <key>ProgramArguments</key>
  <array>
    <string>$(launcher "$1")</string><string>-c</string>
    <string>${PRELUDE}${4:-}exec $2</string>
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key><string>$ENV_PATH</string>
    <key>SHELL</key><string>/bin/zsh</string>
  </dict>
  <key>RunAtLoad</key><true/>
$3
  <key>StandardOutPath</key><string>$LOGS/$1.log</string>
  <key>StandardErrorPath</key><string>$LOGS/$1.log</string>
</dict>
</plist>
PL
}

plist "$SERVE_LABEL" "\"$APP/basecamp\" serve -addr :$PORT -web \"$APP/web\" -data \"$DATA\"" \
  "  <key>KeepAlive</key><true/>"
plist "$SCAN_LABEL" "\"$APP/basecamp\" scan -o \"$DATA/scan.json\"" \
  "  <key>StartInterval</key><integer>$SCAN_EVERY</integer>"
# macOS shows the list of devices to its own arp, not to basecamp, so this job's shell passes it in. It has to
# be read before the exec: after it, macOS counts arp as started by basecamp and shows it nothing.
# `arp -anl` adds which entries expired: devices that left (cli/devices_neighbors.go).
plist "$JOBS_LABEL" "\"$APP/basecamp\" jobs -launchd -neighbors -o \"$DATA/jobs.json\" &lt;&lt;&lt;\"\$neighbors\"" \
  "  <key>StartInterval</key><integer>$JOBS_EVERY</integer>" \
  "neighbors=\$(\"$APP/basecamp\" wake; /usr/sbin/arp -an; /usr/sbin/arp -anl); "

start "$SCAN_LABEL"
start "$JOBS_LABEL"
start "$SERVE_LABEL"
echo "Installed $SERVE_LABEL on port $PORT: http://localhost:$PORT"
echo "Installed $SCAN_LABEL: scans every $((SCAN_EVERY / 60)) min into $DATA/scan.json (logs in $LOGS)"
echo "Installed $JOBS_LABEL: checks jobs every $((JOBS_EVERY / 60)) min into $DATA/jobs.json"

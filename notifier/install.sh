#!/bin/zsh
# Builds the "Mac mini" notifier app into ~/Applications. Scripts call
#   ~/Applications/Mac\ mini.app/Contents/MacOS/notify --title borrowd --body "…" --sound Submarine --image borrowd
# The first notification asks once whether "Mac mini" may send notifications (System Settings >
# Notifications > Mac mini). Re-run after changing anything here.
set -eu
SRC="${0:A:h}"
APP="$HOME/Applications/Mac mini.app"
BUILD="$(mktemp -d)"
trap 'rm -rf "$BUILD"' EXIT

mkdir -p "$BUILD/icon.iconset" "$BUILD/projects"
swift "$SRC/render.swift" "$BUILD"
for s in 16 32 128 256 512; do
  cp "$BUILD/icon_$s.png" "$BUILD/icon.iconset/icon_${s}x${s}.png"
  cp "$BUILD/icon_$((s*2)).png" "$BUILD/icon.iconset/icon_${s}x${s}@2x.png"
done

rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources/projects"
iconutil -c icns "$BUILD/icon.iconset" -o "$APP/Contents/Resources/AppIcon.icns"
cp "$BUILD"/projects/*.png "$APP/Contents/Resources/projects/"
# Notification sounds must be inside the app (or ~/Library/Sounds) to be found by name.
cp /System/Library/Sounds/*.aiff "$APP/Contents/Resources/"
cat >"$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>com.webdevmario.macmini-notify</string>
  <key>CFBundleName</key><string>Mac mini</string>
  <key>CFBundleDisplayName</key><string>Mac mini</string>
  <key>CFBundleExecutable</key><string>notify</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSUIElement</key><true/>
</dict></plist>
PLIST
swiftc -O "$SRC/main.swift" -o "$APP/Contents/MacOS/notify"
codesign -s - --force "$APP"
/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "$APP"
echo "Installed $APP"

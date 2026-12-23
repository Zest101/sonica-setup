#!/bin/sh
# Renders icon.svg into the macOS and Windows icons. Needed only after changing
# the drawing: the results are committed. Requires Google Chrome and ImageMagick.
set -eu
cd "$(dirname "$0")"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

chrome="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
"$chrome" --headless=new --disable-gpu --no-first-run --user-data-dir="$tmp/profile" --window-size=1024,1024 \
	--force-device-scale-factor=1 --default-background-color=00000000 --hide-scrollbars \
	--screenshot="$tmp/icon.png" "file://$PWD/icon.svg" >/dev/null 2>&1 &
pid=$!
# Headless Chrome may not exit by itself after writing the file.
for _ in $(seq 100); do [ -s "$tmp/icon.png" ] && break; sleep 0.2; done
sleep 0.5
kill "$pid" 2>/dev/null || true
wait "$pid" 2>/dev/null || true

mkdir "$tmp/icon.iconset"
for s in 16 32 128 256 512; do
	magick "$tmp/icon.png" -resize ${s}x${s} "$tmp/icon.iconset/icon_${s}x${s}.png"
	magick "$tmp/icon.png" -resize $((s * 2))x$((s * 2)) "$tmp/icon.iconset/icon_${s}x${s}@2x.png"
done
iconutil -c icns -o icon.icns "$tmp/icon.iconset"

# Windows icons have no margin around the shape.
magick "$tmp/icon.png" -trim +repage -resize 256x256 "$tmp/win.png"
magick "$tmp/win.png" -define icon:auto-resize=256,64,48,32,24,16 icon.ico
(cd ../../cmd/sonica-setup && go run github.com/tc-hib/go-winres@v0.3.3 simply \
	--arch amd64 --manifest gui --icon ../../packaging/icon/icon.ico \
	--product-name "Sonica Setup" --file-description "Sonica Setup")

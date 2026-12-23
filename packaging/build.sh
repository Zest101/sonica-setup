#!/bin/sh
# Builds the command-line tool and the setup wizard for macOS (universal) and
# Windows into bin/. Runs on macOS. VERSION is a number such as 0.1.0.
set -eu
cd "$(dirname "$0")/.."

version=${VERSION:-0.0.0}
export MACOSX_DEPLOYMENT_TARGET=13.0
app="bin/Sonica Setup.app"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# -trimpath keeps local directory names out of the binaries.
cli() { go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$1" ./cmd/sonica; }
wizard() { go build -trimpath -tags desktop,production -ldflags "-s -w $2" -o "$1" ./cmd/sonica-setup; }

mkdir -p bin
GOOS=windows GOARCH=amd64 cli bin/sonica.exe
GOOS=windows GOARCH=amd64 wizard bin/SonicaSetup.exe "-H windowsgui"

for arch in arm64 amd64; do
	GOOS=darwin GOARCH=$arch CGO_ENABLED=0 cli "$tmp/sonica-$arch"
	clang_arch=$arch
	[ $arch = amd64 ] && clang_arch=x86_64
	GOOS=darwin GOARCH=$arch CGO_ENABLED=1 CC="clang -arch $clang_arch" \
		CGO_CFLAGS="-Wno-deprecated-declarations" CGO_LDFLAGS="-framework UniformTypeIdentifiers" \
		wizard "$tmp/setup-$arch" ""
done
lipo -create -output bin/sonica "$tmp/sonica-arm64" "$tmp/sonica-amd64"

rm -rf "$app" # a running copy keeps its old files
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
sed "s/@VERSION@/$version/" packaging/Info.plist >"$app/Contents/Info.plist"
cp packaging/icon/icon.icns "$app/Contents/Resources/icon.icns"
lipo -create -output "$app/Contents/MacOS/sonica-setup" "$tmp/setup-arm64" "$tmp/setup-amd64"
# Ad-hoc signatures: macOS still blocks a downloaded copy until the user allows it.
codesign --force --sign - bin/sonica
codesign --force --sign - "$app"

#!/bin/sh
# Packs the results of build.sh into dist/. VERSION must be the same.
set -eu
cd "$(dirname "$0")/.."

version=${VERSION:?set VERSION, for example 0.1.0}
rm -rf dist
mkdir dist
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# Licenses of everything compiled into the binaries, including Go itself.
{
	echo "This program includes the following components."
	{
		GOOS=darwin GOARCH=arm64 go list -tags desktop,production -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./...
		GOOS=windows GOARCH=amd64 go list -tags desktop,production -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./...
	} | sort -u | while read -r path ver dir; do
		printf '\n=== %s %s ===\n\n' "$path" "$ver"
		found=
		for f in "$dir"/LICENSE* "$dir"/COPYING*; do
			[ -f "$f" ] && cat "$f" && found=1
		done
		[ -n "$found" ] || { echo "no license file for $path" >&2; exit 1; }
	done
	printf '\n=== Go ===\n\n'
	goroot=$(go env GOROOT)
	cat "$goroot/LICENSE" 2>/dev/null || cat "$goroot/../LICENSE" # the latter is Homebrew
} >"$tmp/THIRD_PARTY_LICENSES.txt"
cp LICENSE "$tmp/LICENSE.txt"

pack() { # <archive name> <file>...
	name=$1
	shift
	mkdir "$tmp/$name"
	cp -R "$@" "$tmp/LICENSE.txt" "$tmp/THIRD_PARTY_LICENSES.txt" "$tmp/$name/"
	(cd "$tmp/$name" && ditto -c -k --norsrc . "$OLDPWD/dist/$name.zip")
}
pack "SonicaSetup-$version-macos" "bin/Sonica Setup.app"
pack "SonicaSetup-$version-windows-x64" bin/SonicaSetup.exe
pack "sonica-cli-$version-macos" bin/sonica
pack "sonica-cli-$version-windows-x64" bin/sonica.exe
(cd dist && shasum -a 256 -- *.zip >SHA256SUMS.txt)

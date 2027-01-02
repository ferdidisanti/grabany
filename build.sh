#!/bin/sh
# Builds GrabAny.exe (works from Linux, macOS or Git Bash) and, if zip is installed, the release zip.
set -e
cd "$(dirname "$0")"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o GrabAny.exe .
cp GrabAny.exe "Uninstall GrabAny.exe" # same program; the name selects uninstalling
if command -v zip >/dev/null; then
	version=$(sed -n 's/.*"version": "\(.*\)".*/\1/p' extension/manifest.json)
	rm -f GrabAny-v*.zip
	zip -q "GrabAny-v$version.zip" GrabAny.exe "Uninstall GrabAny.exe" README.md
fi

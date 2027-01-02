#!/bin/sh
# Builds GrabAny.exe (works from Linux, macOS or Git Bash) and, if zip is installed, the release zip.
set -e
cd "$(dirname "$0")"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o GrabAny.exe .
cp GrabAny.exe "Uninstall GrabAny.exe" # same program; the name selects uninstalling
if command -v zip >/dev/null; then
	version=$(sed -n 's/.*"version": "\(.*\)".*/\1/p' extension/manifest.json)
	rm -f GrabAny-v*.zip
	# In a folder of its own, as that is where GrabAny installs itself.
	dir=$(mktemp -d)
	mkdir "$dir/GrabAny"
	cp GrabAny.exe "Uninstall GrabAny.exe" README.md "$dir/GrabAny"
	(cd "$dir" && zip -qr GrabAny.zip GrabAny)
	mv "$dir/GrabAny.zip" "GrabAny-v$version.zip"
	rm -r "$dir"
fi

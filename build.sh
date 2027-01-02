#!/bin/sh
# Builds ClickGrab.exe (works from Linux, macOS or Git Bash).
cd "$(dirname "$0")" && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o ClickGrab.exe .

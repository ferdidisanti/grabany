#!/bin/sh
# Builds GrabAny.exe (works from Linux, macOS or Git Bash).
cd "$(dirname "$0")" && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o GrabAny.exe .

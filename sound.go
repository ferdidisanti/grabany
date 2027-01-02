package main

// Saving only the sound of a video.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var errNoSound = errors.New("no sound in it")

// soundOf makes an MP3 of a video file and deletes the video.
func soundOf(ctx context.Context, video string) (string, error) {
	mp3 := strings.TrimSuffix(video, filepath.Ext(video)) + ".mp3"
	cmd := exec.CommandContext(ctx, toolPath("ffmpeg"), "-v", "error", "-y", "-i", video, "-vn", "-c:a", "libmp3lame", "-q:a", "0", mp3)
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		os.Remove(mp3)
		if strings.Contains(string(out), "not contain any stream") {
			return "", errNoSound
		}
		return "", errors.New("making the MP3: " + lastLine(string(out)))
	}
	os.Remove(video)
	return mp3, nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

var language = regexp.MustCompile(`^[a-z]{2,3}$`)

// subtitleLanguages turns the browser's languages into yt-dlp's notation.
func subtitleLanguages(list []string) string {
	var out []string
	for _, l := range list {
		if l, _, _ = strings.Cut(strings.ToLower(l), "-"); language.MatchString(l) {
			out = append(out, l+"(-.*)?")
		}
	}
	return strings.Join(out, ",")
}

package main

// What the buttons on the message after a download do.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Only files of these kinds are ever opened or deleted, whatever is asked.
var mediaFiles = []string{".mp4", ".mkv", ".webm", ".mov", ".m4v", ".avi", ".flv", ".ts", ".3gp", ".ogv",
	".mp3", ".m4a", ".opus", ".ogg", ".aac", ".flac", ".wav", ".weba",
	".jpg", ".jpeg", ".jfif", ".png", ".gif", ".webp", ".avif", ".bmp", ".svg", ".tif", ".tiff", ".heic", ".heif", ".jxl", ".ico"}

func isMedia(path string) bool {
	return slices.Contains(mediaFiles, strings.ToLower(filepath.Ext(path)))
}

// fileAction carries out a button: open, show or undo.
func fileAction(req *Request) Status {
	s := Status{ID: req.ID, State: "note"}
	st, err := os.Stat(req.Path)
	if err != nil || !filepath.IsAbs(req.Path) {
		s.Title, s.Text = "Not found", "That file isn't there anymore. It may have been moved or renamed."
		return s
	}
	switch req.Type {
	case "open":
		if !st.IsDir() && !isMedia(req.Path) {
			err = errors.New("GrabAny only opens pictures, videos and sound.")
		} else {
			err = openFile(req.Path)
		}
	case "show":
		if st.IsDir() {
			err = openFile(req.Path)
		} else {
			err = showFile(req.Path)
		}
	case "undo":
		if st.IsDir() || !isMedia(req.Path) {
			err = errors.New("Only single files can be undone.")
		} else if err = recycle(req.Path); err == nil {
			s.Title, s.Text = "Undone", filepath.Base(req.Path)+" is in the Recycle Bin."
			return s
		}
	}
	if err != nil {
		s.Title, s.Text = "That didn't work", err.Error()
		return s
	}
	return Status{}
}

// filesIn is used to tell a new file from one that was there already.
func filesIn(dir string) map[string]bool {
	list, _ := os.ReadDir(dir)
	names := make(map[string]bool, len(list))
	for _, f := range list {
		names[f.Name()] = true
	}
	return names
}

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

// fileAction carries out a button: open, show, undo or move.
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
			addHistory(Entry{Was: req.Path, Gone: true})
			s.Title, s.Text = "Undone", filepath.Base(req.Path)+" is in the Recycle Bin."
			return s
		}
	}
	if req.Type == "move" {
		if st.IsDir() || !isMedia(req.Path) {
			err = errors.New("Only single files can be moved.")
		} else if err = checkDir(req); err == nil {
			s.Path = req.Path
			if !sameDir(filepath.Dir(req.Path), saveDir(req)) {
				s.Path, err = moveFile(req.Path, saveDir(req))
			}
			if err == nil {
				addHistory(Entry{Was: req.Path, Path: s.Path})
				s.Title, s.Text, s.Actions = "Moved to "+dirName(req), filepath.Base(s.Path), fileButtons
				return s
			}
		}
	}
	if err != nil {
		s.Path = ""
		s.Title, s.Text = "That didn't work", err.Error()
		return s
	}
	return Status{}
}

var fileButtons = []string{"open", "show", "move", "undo"}

// moveFile moves a file to another folder, under a new name if its own is taken there.
func moveFile(path, dir string) (string, error) {
	ext := filepath.Ext(path)
	dst, f, err := newFile(dir, strings.TrimSuffix(filepath.Base(path), ext), ext)
	if err != nil {
		return "", err
	}
	f.Close()
	if os.Rename(path, dst) == nil { // over the empty file just made
		return dst, nil
	}
	if err := copyFile(path, dst); err != nil { // another drive
		os.Remove(dst)
		return "", err
	}
	return dst, os.Remove(path)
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

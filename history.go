package main

// A list of what was saved and where it came from, kept in history.jsonl on this PC.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Source is where something came from, as far as known.
type Source struct {
	Page   string `json:"page,omitempty"`
	Title  string `json:"title,omitempty"`
	Author string `json:"author,omitempty"`
}

// Entry is one line of the file.
type Entry struct {
	ID    string `json:"id,omitempty"`
	Time  int64  `json:"time,omitempty"`
	Path  string `json:"path,omitempty"`
	Files int    `json:"files,omitempty"` // for an album, where Path is its folder
	Source
	Keys    []string `json:"keys,omitempty"` // see duplicate.go
	Hash    string   `json:"hash,omitempty"`
	Missing bool     `json:"missing,omitempty"` // only in answers: the file isn't there anymore

	// Later lines can change an earlier one: the file that was at Was is now at Path, or Gone.
	Was  string `json:"was,omitempty"`
	Gone bool   `json:"gone,omitempty"`
}

const maxHistory = 20000

var historyMu sync.Mutex

func historyFile() string { return filepath.Join(homeDir(), "history.jsonl") }

func addHistory(e Entry) {
	historyMu.Lock()
	defer historyMu.Unlock()
	b, _ := json.Marshal(e)
	f, err := os.OpenFile(historyFile(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = f.Write(append(b, '\n')) // one write, so other browsers' lines don't mix with it
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		log.Print("history: ", err)
	}
}

// record notes a finished download, unless it came from a private window or the list is off.
func record(req *Request, path string, files int, found Source) {
	if req.Private || !req.History {
		return
	}
	s := req.Source
	if found.Page != "" {
		s.Page = found.Page
	}
	if found.Title != "" {
		s.Title = found.Title
	}
	if found.Author != "" {
		s.Author = found.Author
	}
	e := Entry{ID: rand.Text()[:12], Time: time.Now().Unix(), Path: path, Files: files, Source: s}
	if files == 0 {
		e.Keys, e.Hash = keysOf(req), pictureHash(path)
	}
	addHistory(e)
}

// readHistory returns the list, oldest first.
func readHistory() []Entry {
	historyMu.Lock()
	defer historyMu.Unlock()
	f, err := os.Open(historyFile())
	if err != nil {
		return nil
	}
	defer f.Close()
	var list []Entry
	lines := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var e Entry
		if lines++; json.Unmarshal(sc.Bytes(), &e) != nil {
			continue // cut off by a crash
		}
		if e.Was == "" {
			list = append(list, e)
			continue
		}
		for i := len(list) - 1; i >= 0; i-- {
			if list[i].Path == e.Was || list[i].ID == e.Was {
				if e.Gone {
					list = slices.Delete(list, i, i+1)
				} else {
					list[i].Path = e.Path
				}
				break
			}
		}
	}
	if len(list) > maxHistory+1000 || lines > 2*len(list)+1000 {
		list = list[max(0, len(list)-maxHistory):]
		writeHistory(list)
	}
	return list
}

func writeHistory(list []Entry) {
	var b bytes.Buffer
	for _, e := range list {
		line, _ := json.Marshal(e)
		b.Write(append(line, '\n'))
	}
	tmp := historyFile() + ".new"
	if err := os.WriteFile(tmp, b.Bytes(), 0o600); err != nil {
		log.Print("history: ", err)
		return
	}
	if err := os.Rename(tmp, historyFile()); err != nil {
		log.Print("history: ", err)
	}
}

// searchHistory returns matches, newest first, and whether there are more.
func searchHistory(query string, skip int) (found []Entry, more bool) {
	const page = 60
	words := strings.Fields(strings.ToLower(query))
	list := readHistory()
	for i := len(list) - 1; i >= 0; i-- {
		e := list[i]
		text := strings.ToLower(strings.Join([]string{e.Path, e.Page, e.Title, e.Author}, "\n"))
		if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if len(found) == page {
			return found, true
		}
		e.Keys, e.Hash = nil, ""
		_, err := os.Stat(e.Path)
		e.Missing = err != nil
		found = append(found, e)
	}
	return found, false
}

var thumbs = make(chan struct{}, 4) // how many to make at a time

// thumbnail returns a small picture of a saved file, as a data: address, or "".
func thumbnail(path string) string {
	if !isMedia(path) || !filepath.IsAbs(path) {
		return ""
	}
	thumbs <- struct{}{}
	defer func() { <-thumbs }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, at := range []string{"1", "0"} { // a video's first picture is often black
		cmd := exec.CommandContext(ctx, toolPath("ffmpeg"), "-v", "error", "-ss", at, "-i", path, "-frames:v", "1",
			"-vf", "scale='min(192,iw)':-2", "-f", "image2pipe", "-c:v", "mjpeg", "-q:v", "5", "-")
		hideWindow(cmd)
		if out, _ := cmd.Output(); len(out) > 0 {
			return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(out)
		}
	}
	return ""
}

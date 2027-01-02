package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// Attempt is one way of getting the clicked video.
type Attempt struct {
	URL string `json:"url"`
	// Kind: "page" = any web page, "site" = page, but only if yt-dlp has
	// dedicated support for the site, "direct" = the media file or stream itself,
	// "image" = a picture, at any of URLs, "gallery" = the original of a picture
	// belonging to one of the posts in URLs, "album" = everything in the first
	// of URLs that is an album, "stream" = an HLS stream to be fetched without yt-dlp.
	Kind     string  `json:"kind"`
	Referer  string  `json:"referer"`
	Duration float64 `json:"duration"` // if set, reject videos of another length
	Single   bool    `json:"single"`   // reject channels and playlists

	URLs []string `json:"urls"`
	Name string   `json:"name"` // file name if the address has none

	// For "gallery": the picture on screen, its width/height, and where it links.
	Src   string  `json:"src"`
	Ratio float64 `json:"ratio"`
	Link  string  `json:"link"`
}

type Cookie struct {
	Domain   string `json:"domain"`
	HostOnly bool   `json:"hostOnly"`
	Path     string `json:"path"`
	Secure   bool   `json:"secure"`
	Expires  int64  `json:"expires"`
	Name     string `json:"name"`
	Value    string `json:"value"`
}

type Request struct {
	Type      string    `json:"type"`
	ID        string    `json:"id"`
	Attempts  []Attempt `json:"attempts"`
	Cookies   []Cookie  `json:"cookies"` // for "cookies", the answer to the state "login"
	Off       bool      `json:"off"`     // the same: logins are switched off
	UserAgent string    `json:"userAgent"`
	Dir       string    `json:"dir"`  // where to save; "" = Downloads
	Code      string    `json:"code"` // for "pixiv-code"
	Path      string    `json:"path"` // for "open", "show", "undo" and "move": what was saved; for "job-pause" and "job-cancel": the ID

	MaxHeight int      `json:"maxHeight"` // of videos; 0 = the best there is
	Audio     bool     `json:"audio"`     // only the sound of videos
	Subtitles []string `json:"subtitles"` // languages wanted

	Source  Source `json:"source"`
	History bool   `json:"history"` // keep it in the list
	Private bool   `json:"private"` // from a private window: never in the list
	Queue   bool   `json:"queue"`   // one of several: wait for a turn
	Again   bool   `json:"again"`   // even if it was saved before
	Query   string `json:"query"`   // for "history"
	Skip    int    `json:"skip"`

	login *login
}

type Status struct {
	ID      string   `json:"id"`
	State   string   `json:"state"` // work, login (send cookies, if allowed), saved (but still looking for better), done, have (saved before), paused, busy (the answer to "resume"), error, note (the answer to a button); for Pixiv: open, connected, disconnected, error; "folder" with the path in Text
	Title   string   `json:"title,omitempty"`
	Text    string   `json:"text"`
	Percent *float64 `json:"percent,omitempty"`
	Path    string   `json:"path,omitempty"`    // what was saved
	Actions []string `json:"actions,omitempty"` // buttons to offer: again, open, show, move, undo, retry
	Items   []Entry  `json:"items,omitempty"`   // for "history"
	More    bool     `json:"more,omitempty"`
	Jobs    []Job    `json:"jobs,omitempty"`
}

// Native messaging: each message is a 32-bit length followed by JSON.
func readMessage(r io.Reader) (*Request, error) {
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return nil, err
	}
	if n > 64<<20 {
		return nil, errors.New("message too large")
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	req := new(Request)
	return req, json.Unmarshal(buf, req)
}

func runHost(in io.Reader, out io.Writer) {
	openLog()
	cleanPartial()
	var mu sync.Mutex
	send := func(s Status) {
		b, _ := json.Marshal(s)
		mu.Lock()
		defer mu.Unlock()
		binary.Write(out, binary.LittleEndian, uint32(len(b)))
		out.Write(b)
	}

	var jobsMu sync.Mutex
	type running struct {
		cancel context.CancelCauseFunc
		login  *login
	}
	jobs := map[string]running{}
	var wg sync.WaitGroup
	pixivCodes := make(chan string, 1)
	for {
		req, err := readMessage(in)
		if err != nil {
			break // browser closed the connection
		}
		switch req.Type {
		case "jobs":
			send(Status{ID: req.ID, State: "jobs", Jobs: listJobs()})
		case "job-pause", "job-cancel":
			go func() {
				stopJob(req.Path, strings.TrimPrefix(req.Type, "job-"))
				send(Status{ID: req.ID, State: "jobs", Jobs: listJobs()})
			}()
		case "warm": // a click is about to come
			go prepare()
		case "open", "show", "undo", "move":
			go func() {
				if s := fileAction(req); s.State != "" {
					send(s)
				}
			}()
		case "history":
			items, more := searchHistory(req.Query, req.Skip)
			send(Status{ID: req.ID, State: "history", Items: items, More: more})
		case "history-remove": // only from the list; "" = everything
			if req.Path == "" {
				historyMu.Lock()
				os.Remove(historyFile())
				historyMu.Unlock()
			} else {
				addHistory(Entry{Was: req.Path, Gone: true})
			}
			send(Status{ID: req.ID, State: "history"})
		case "thumb":
			go func() { send(Status{ID: req.ID, State: "thumb", Text: thumbnail(req.Path)}) }()
		case "pixiv-status":
			send(Status{ID: req.ID, State: pixivState()})
		case "pick-folder":
			go func() { // not waited for: closing the browser closes the window too
				path, err := pickFolder()
				if err != nil {
					send(Status{ID: req.ID, State: "error", Title: "No folder chosen", Text: err.Error()})
					return
				}
				send(Status{ID: req.ID, State: "folder", Text: path})
			}()
		case "pixiv-code":
			select {
			case pixivCodes <- req.Code:
			default:
			}
		case "grab", "resume", "pixiv-connect", "pixiv-disconnect":
			ctx, cancel := context.WithCancelCause(context.Background())
			req.login = newLogin(func() { send(Status{ID: req.ID, State: "login"}) })
			jobsMu.Lock()
			jobs[req.ID] = running{cancel, req.login}
			jobsMu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer cancel(nil)
				switch req.Type {
				case "grab":
					j, err := newJob(req)
					if err != nil {
						send(failed(req.ID, failure{"Download failed", "Can't create a temporary folder: " + err.Error(), true}))
						break
					}
					j.run(ctx, cancel, send)
				case "resume":
					j, err := openJob(req.ID, time.Second)
					if err != nil { // finished, or being worked on already
						send(Status{ID: req.ID, State: "busy"})
						break
					}
					j.req.login = req.login
					j.run(ctx, cancel, send)
				case "pixiv-connect":
					pixivConnect(ctx, req.ID, pixivCodes, send)
				case "pixiv-disconnect":
					pixivDisconnect(req.ID, send)
				}
				jobsMu.Lock()
				delete(jobs, req.ID)
				jobsMu.Unlock()
			}()
		case "cancel":
			jobsMu.Lock()
			if j, ok := jobs[req.ID]; ok {
				j.cancel(nil)
			}
			jobsMu.Unlock()
		case "cookies":
			jobsMu.Lock()
			if j, ok := jobs[req.ID]; ok && j.login != nil {
				select {
				case j.login.reply <- req:
				default:
				}
			}
			jobsMu.Unlock()
		}
	}
	// The browser ends this program soon. Another one goes on with the downloads.
	jobsMu.Lock()
	busy := len(jobs) > 0
	if busy {
		startDetached("continue")
	}
	for _, j := range jobs {
		j.cancel(errHandOff)
	}
	jobsMu.Unlock()
	wg.Wait()
	dropWarm()
	if !busy {
		updateIfOld()
	}
}

func updateIfOld() {

	// Sites change constantly; keep the tools current, at most once a day.
	if st, err := os.Stat(updateStamp()); err != nil || time.Since(st.ModTime()) > 24*time.Hour {
		startDetached("update")
	}
}

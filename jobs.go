package main

// Downloads that can be paused, and go on after the browser is closed.
//
// Each has a folder partial/job-ID with its request (never your cookies), what is
// known about it so far, and the unfinished files. Whoever works on it holds its lock:
// the program the browser started or, once that is closed, one running on its own.
// Downloads from private windows leave no request there, so they end with the browser.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Why a download was stopped. Any other reason means it was cancelled.
var (
	errPause   = errors.New("paused")
	errHandOff = errors.New("the browser was closed")
	errAway    = errors.New("needs a login while the browser is closed")
)

var turns = make(chan struct{}, 4) // how many of a selection to fetch at a time

const keepFailed = 7 * 24 * time.Hour

// Job is a download as shown in the list.
type Job struct {
	ID      string   `json:"id"`
	State   string   `json:"state"` // work, stopped (nobody is working on it), paused, waiting (for the browser), failed
	Title   string   `json:"title,omitempty"`
	Text    string   `json:"text,omitempty"`
	Percent *float64 `json:"percent,omitempty"`
	Page    string   `json:"page,omitempty"`
	Started int64    `json:"started"`
	URLs    []string `json:"urls,omitempty"` // what a login may be needed for
}

type job struct {
	dir  string
	lock *os.File
	req  *Request

	mu      sync.Mutex
	now     Job
	written time.Time
}

var jobID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

func jobDir(id string) string { return filepath.Join(partialDir(), "job-"+id) }

// newJob makes the folder for a click. Trying again goes on with what the first try left.
func newJob(req *Request) (*job, error) {
	id := req.ID
	if !jobID.MatchString(id) {
		id = rand.Text()
	}
	dir := jobDir(id)
	os.MkdirAll(dir, 0o755)
	lock, err := lockFile(filepath.Join(dir, "lock"))
	if err != nil { // someone else is using that name
		dir = jobDir(rand.Text())
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		if lock, err = lockFile(filepath.Join(dir, "lock")); err != nil {
			return nil, err
		}
	}
	j := &job{dir: dir, lock: lock, req: req}
	os.Remove(filepath.Join(dir, "stop"))
	if req.Private {
		os.Remove(filepath.Join(dir, "job.json"))
		return j, nil
	}
	saved := *req
	saved.Cookies = nil
	b, _ := json.Marshal(saved)
	if err := writeWhole(filepath.Join(dir, "job.json"), b); err != nil {
		j.close()
		return nil, err
	}
	title := req.Source.Title
	j.now = Job{State: "work", Title: title, Page: req.Source.Page, Started: time.Now().Unix()}
	j.write()
	return j, nil
}

// openJob takes over a job nobody is working on, waiting for that for a while.
func openJob(id string, wait time.Duration) (*job, error) {
	if !jobID.MatchString(id) {
		return nil, errors.New("no such download")
	}
	dir := jobDir(id)
	for end := time.Now().Add(wait); ; time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "job.json")); err != nil {
			return nil, err // finished or cancelled
		}
		lock, err := lockFile(filepath.Join(dir, "lock"))
		if err != nil {
			if time.Now().After(end) {
				return nil, err
			}
			continue
		}
		j := &job{dir: dir, lock: lock, req: new(Request)}
		b, err := os.ReadFile(filepath.Join(dir, "job.json"))
		if err == nil {
			err = json.Unmarshal(b, j.req)
		}
		if err != nil {
			j.close()
			return nil, err
		}
		j.req.Again = true // the question was answered when it started
		j.now = readState(dir)
		os.Remove(filepath.Join(dir, "stop"))
		return j, nil
	}
}

func (j *job) close() { j.lock.Close() }

func (j *job) remove() {
	j.close()
	for range 20 {
		if os.RemoveAll(j.dir) == nil {
			return
		}
		time.Sleep(50 * time.Millisecond) // the list was just looking at it
	}
}

func readState(dir string) (s Job) {
	b, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	json.Unmarshal(b, &s)
	return s
}

// write saves the state. The caller holds the lock, or is the only one.
func (j *job) write() {
	if !j.req.Private {
		b, _ := json.Marshal(j.now)
		writeWhole(filepath.Join(j.dir, "state.json"), b)
		j.written = time.Now()
	}
}

// writeWhole replaces a file in one go, so that it is never half written.
func writeWhole(path string, b []byte) (err error) {
	tmp := path + ".new"
	if err = os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	for range 10 {
		if err = os.Rename(tmp, path); err == nil {
			return nil
		}
		time.Sleep(20 * time.Millisecond) // being read
	}
	return err
}

// note keeps the list up to date with what is told to the browser.
func (j *job) note(s Status) {
	j.mu.Lock()
	defer j.mu.Unlock()
	switch s.State {
	case "work":
		j.now.Text, j.now.Percent = s.Text, s.Percent
		if j.now.Title == "" {
			j.now.Title = s.Title
		}
		if time.Since(j.written) < time.Second {
			return
		}
	case "saved": // it is in your folder, so there is nothing to go on with
		j.now.State = "saved"
	default:
		return
	}
	j.write()
}

// run does the download and leaves the folder behind only if there is a use for it.
func (j *job) run(ctx context.Context, cancel context.CancelCauseFunc, send func(Status)) {
	j.now.State = "work"
	j.now.Text = ""
	if j.req.Queue {
		j.now.Text = "Waiting for its turn"
	}
	j.write()
	over := make(chan struct{})
	go func() { // whoever shows the list may be another program, so it leaves a note
		for {
			select {
			case <-over:
				return
			case <-time.After(250 * time.Millisecond):
			}
			if b, err := os.ReadFile(filepath.Join(j.dir, "stop")); err == nil {
				if string(b) == "pause" {
					cancel(errPause)
				} else {
					cancel(context.Canceled)
				}
				return
			}
		}
	}()
	var last Status
	if j.req.Queue {
		select {
		case turns <- struct{}{}:
			defer func() { <-turns }()
		case <-ctx.Done():
		}
	}
	grab(ctx, j.req, j.dir, func(s Status) {
		last = s
		j.note(s)
		if s.State != "done" && s.State != "error" && s.State != "have" {
			send(s)
		}
	})
	close(over)
	dropCookies(j.dir)
	cause := context.Cause(ctx)
	end := func(state, text string) {
		j.now.State, j.now.Text = state, text
		j.write()
		j.close()
	}
	switch {
	case last.State == "done" || last.State == "have":
		j.remove()
	case last.State == "error":
		if slices.Contains(last.Actions, "retry") && !j.req.Private {
			if j.now.Title == "" {
				j.now.Title = last.Title
			}
			end("failed", last.Title+". "+last.Text)
		} else {
			j.remove()
		}
	case j.req.Private || j.now.State == "saved":
		j.remove()
	case cause == errPause:
		end("paused", "")
		send(Status{ID: j.req.ID, State: "paused", Title: "Paused", Text: j.now.Title, Percent: j.now.Percent, Actions: []string{"resume"}})
		return
	case cause == errAway:
		end("waiting", "Needs your login, so it goes on when you open the browser again.")
	case cause == errHandOff:
		end("work", j.now.Text)
	default:
		j.remove()
	}
	if last.State == "done" || last.State == "have" || last.State == "error" {
		send(last)
	}
}

func dropCookies(dir string) {
	files, _ := filepath.Glob(filepath.Join(dir, "cookies-*.txt"))
	for _, f := range files {
		os.Remove(f)
	}
}

// inUse tells whether someone is working on the job in dir.
func inUse(dir string) bool {
	f, err := lockFile(filepath.Join(dir, "lock"))
	if err == nil {
		f.Close()
	}
	return err != nil
}

func listJobs() []Job {
	list := []Job{}
	dirs, _ := filepath.Glob(filepath.Join(partialDir(), "job-*"))
	for _, dir := range dirs {
		b, err := os.ReadFile(filepath.Join(dir, "job.json"))
		if err != nil {
			continue
		}
		var req Request
		json.Unmarshal(b, &req)
		s := readState(dir)
		s.ID = strings.TrimPrefix(filepath.Base(dir), "job-")
		if s.State == "saved" {
			continue
		}
		if s.State == "work" && !inUse(dir) {
			s.State = "stopped"
		}
		for _, a := range req.Attempts {
			for _, u := range append([]string{a.URL}, a.URLs...) {
				if strings.HasPrefix(u, "http") {
					s.URLs = append(s.URLs, u)
				}
			}
		}
		list = append(list, s)
	}
	slices.SortFunc(list, func(a, b Job) int { return int(b.Started - a.Started) })
	return list
}

// stopJob pauses or cancels a download, whoever is working on it.
func stopJob(id, how string) {
	if !jobID.MatchString(id) {
		return
	}
	dir := jobDir(id)
	if _, err := os.Stat(dir); err != nil {
		return
	}
	writeWhole(filepath.Join(dir, "stop"), []byte(how))
	if j, err := openJob(id, 600*time.Millisecond); err == nil { // nobody is, or it just stopped
		if how == "pause" {
			j.now.State = "paused"
			j.write()
			j.close()
		} else {
			j.remove()
		}
	}
}

// continueJobs goes on with what was unfinished when the browser was closed.
func continueJobs() {
	openLog()
	cleanPartial()
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, l := range listJobs() {
		if l.State != "work" && l.State != "stopped" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			j, err := openJob(l.ID, 15*time.Second) // the other one is still stopping
			if err != nil {
				return
			}
			if j.now.State != "work" { // paused, or finished after all
				j.close()
				return
			}
			ctx, cancel := context.WithCancelCause(context.Background())
			defer cancel(nil)
			j.req.login = newLogin(func() { cancel(errAway) })
			j.run(ctx, cancel, func(Status) {})
		}()
	}
	wg.Wait()
	dropWarm()
	cleanPartial()
	updateIfOld()
}

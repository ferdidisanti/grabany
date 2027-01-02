package main

import (
	"bytes"
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// An interrupted download goes on where it was, and only if the file is the same.
func TestSaveResumes(t *testing.T) {
	data := make([]byte, 12<<20+123)
	rand.New(rand.NewSource(1)).Read(data)
	var sent atomic.Int64
	var slow atomic.Bool
	var tag atomic.Value
	var content atomic.Pointer[[]byte]
	content.Store(&data)
	tag.Store("")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := tag.Load().(string); v != "" {
			w.Header().Set("ETag", v)
		}
		http.ServeContent(slowWriter{w, r, &sent, &slow}, r, "", time.Time{}, bytes.NewReader(*content.Load()))
	}))
	defer s.Close()
	get := func(path string, limit time.Duration) error {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		return newFetcher(separate, nil, "", "").save(ctx, s.URL, f)
	}
	for _, c := range []struct {
		name, before, after string
		resumes             bool
	}{{"same", `"one"`, `"one"`, true}, {"changed", `"one"`, `"two"`, false}, {"unknown", "", "", false}} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "f")
			tag.Store(c.before)
			slow.Store(true)
			if err := get(path, 700*time.Millisecond); err == nil {
				t.Fatal("not interrupted")
			}
			tag.Store(c.after)
			if c.name == "changed" {
				data = bytes.Clone(data)
				data[0]++
				data[len(data)-1]++
				content.Store(&data)
			}
			slow.Store(false)
			time.Sleep(50 * time.Millisecond)
			sent.Store(0)
			if err := get(path, 20*time.Second); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(path)
			if !bytes.Equal(got, data) {
				t.Fatal("the file is damaged")
			}
			if all := sent.Load() >= int64(len(data)); all == c.resumes {
				t.Errorf("sent %d of %d", sent.Load(), len(data))
			}
			if _, err := os.Stat(path + ".parts"); err == nil {
				t.Error("note left behind")
			}
		})
	}
}

type slowWriter struct {
	http.ResponseWriter
	r    *http.Request
	sent *atomic.Int64
	slow *atomic.Bool
}

func (w slowWriter) Write(b []byte) (int, error) {
	if w.slow.Load() {
		select {
		case <-time.After(25 * time.Millisecond):
		case <-w.r.Context().Done():
			return 0, context.Canceled
		}
	}
	n, err := w.ResponseWriter.Write(b)
	w.sent.Add(int64(n))
	return n, err
}

func TestStreamResumes(t *testing.T) {
	var hits atomic.Int64
	var stop atomic.Int64
	stop.Store(30)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		var n int
		fmt.Sscanf(r.URL.Path, "/%d", &n)
		if n >= int(stop.Load()) {
			w.WriteHeader(404)
			return
		}
		fmt.Fprint(w, strings.Repeat(fmt.Sprintf("%03d.", n), 1000))
	}))
	defer s.Close()
	var segs []segment
	want := ""
	for i := range 60 {
		segs = append(segs, segment{url: fmt.Sprintf("%s/%d?sig=%d", s.URL, i, time.Now().UnixNano()), seconds: 2})
		want += strings.Repeat(fmt.Sprintf("%03d.", i), 1000)
	}
	path := filepath.Join(t.TempDir(), "x")
	f := newFetcher(transport, nil, "", "")
	join := func() error {
		return f.joinSegments(context.Background(), segs, "", path, make(chan struct{}, 8), nil, func(int64, int) {})
	}
	if join() == nil {
		t.Fatal("not interrupted")
	}
	file, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0) // written, but not noted
	file.WriteString("garbage")
	file.Close()
	stop.Store(99)
	hits.Store(0)
	if err := join(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Error("the stream is damaged")
	}
	if hits.Load() != 30 {
		t.Errorf("fetched %d parts again", hits.Load()-30)
	}
}

func TestJobFolders(t *testing.T) {
	t.Setenv("GRABANY_HOME", t.TempDir())
	os.MkdirAll(partialDir(), 0o755)
	a, _ := newJob(&Request{ID: "a", Cookies: []Cookie{{Name: "n", Value: "secret"}}, Attempts: []Attempt{{URL: "https://x.com/1"}}})
	p, _ := newJob(&Request{ID: "p", Private: true, Attempts: []Attempt{{URL: "https://private.com/"}}})
	if l := listJobs(); len(l) != 1 || l[0].ID != "a" || l[0].State != "work" {
		t.Fatal(l)
	}
	if b, _ := os.ReadFile(filepath.Join(a.dir, "job.json")); strings.Contains(string(b), "secret") {
		t.Error("cookies were stored")
	}
	if f, _ := os.ReadDir(p.dir); len(f) != 1 {
		t.Error("a private download left more than its lock: ", f)
	}
	os.WriteFile(filepath.Join(a.dir, "cookies-1.txt"), nil, 0o600)
	a.close()
	p.close()
	cleanPartial()
	if _, err := os.Stat(p.dir); err == nil {
		t.Error("private folder left")
	}
	if _, err := os.Stat(filepath.Join(a.dir, "cookies-1.txt")); err == nil {
		t.Error("cookies left")
	}
	if l := listJobs(); len(l) != 1 || l[0].State != "stopped" {
		t.Error(l)
	}
	stopJob("a", "pause")
	if l := listJobs(); len(l) != 1 || l[0].State != "paused" {
		t.Error(l)
	}
	stopJob("../../x", "cancel")
	stopJob("a", "cancel")
	if l := listJobs(); len(l) != 0 {
		t.Error(l)
	}
}

package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestHistory(t *testing.T) {
	t.Setenv("GRABANY_HOME", t.TempDir())
	paths := func(q string) string {
		found, _ := searchHistory(q, 0)
		var out []string
		for _, e := range found {
			out = append(out, e.Path)
		}
		return strings.Join(out, " ")
	}
	req := &Request{History: true, Source: Source{Page: "https://x.com/a/1", Title: "Red Panda", Author: "Zoé"}}
	record(req, "/d/a.png", 0, Source{})
	record(req, "/d/b.mp4", 0, Source{Title: "Blue whale", Author: "Ann"})
	record(&Request{History: true, Private: true}, "/d/private.png", 0, Source{})
	record(&Request{}, "/d/off.png", 0, Source{})
	for q, want := range map[string]string{
		"": "/d/b.mp4 /d/a.png", "zoé PANDA": "/d/a.png", "whale": "/d/b.mp4", "panda whale": "", "x.com": "/d/b.mp4 /d/a.png",
	} {
		if got := paths(q); got != want {
			t.Errorf("%q: %q", q, got)
		}
	}
	addHistory(Entry{Was: "/d/a.png", Path: "/e/a.png"})
	addHistory(Entry{Was: "/d/b.mp4", Gone: true})
	f, _ := os.OpenFile(historyFile(), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("{\"id\":\"cut o\n")
	f.Close()
	if got := paths(""); got != "/e/a.png" {
		t.Errorf("after changes: %q", got)
	}
	for i := range 130 {
		record(req, fmt.Sprint("/d/", i), 0, Source{})
	}
	a, more := searchHistory("", 60)
	b, last := searchHistory("", 120)
	if len(a) != 60 || !more || a[0].Path != "/d/69" || len(b) != 11 || last {
		t.Error(len(a), more, a[0].Path, len(b), last)
	}
}

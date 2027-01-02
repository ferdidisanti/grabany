package main

// Noticing that something was saved before.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// keysOf names what was clicked, so that it is recognised the next time.
func keysOf(req *Request) []string {
	keys := thingsOf(req)
	if req.Audio && !hasImage(req) {
		for i := range keys {
			keys[i] += " sound" // not the same as having the video
		}
	}
	return keys
}

func thingsOf(req *Request) []string {
	var keys []string
	for _, a := range req.Attempts {
		if a.Kind != "image" {
			continue
		}
		for _, u := range a.URLs {
			if strings.HasPrefix(u, "http") {
				keys = append(keys, "image "+plainURL(u))
			}
		}
		return keys
	}
	if len(req.Attempts) == 0 || req.Attempts[0].Kind == "album" {
		return nil // saving an album again only adds what is new
	}
	best := req.Attempts[0]
	for _, kind := range []string{"stream", "direct"} {
		// The clicked file itself. One with a length is only a guess among what the page loaded.
		i := slices.IndexFunc(req.Attempts, func(a Attempt) bool { return a.Kind == kind && (kind == "stream" || a.Duration == 0) })
		if i >= 0 && (kind == "stream" || best.Kind != "page") {
			return []string{"video " + plainURL(req.Attempts[i].URL)}
		}
	}
	key := "video " + plainURL(best.URL)
	if best.Kind != "page" {
		key += fmt.Sprintf(" %.0f", slices.MaxFunc(req.Attempts, func(a, b Attempt) int { return int(a.Duration - b.Duration) }).Duration)
	}
	return []string{key}
}

// plainURL drops what differs between visits to the same thing.
func plainURL(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	q := u.Query()
	if v := q.Get("v"); v != "" && strings.HasSuffix(u.Hostname(), "youtube.com") {
		q = url.Values{"v": {v}}
	}
	for k := range q {
		if strings.HasPrefix(k, "utm_") || slices.Contains([]string{"igsh", "igshid", "fbclid", "si", "ref_src", "share_id", "is_from_webapp", "sender_device"}, k) {
			q.Del(k)
		}
	}
	// Files often have a signature that changes, and sizes are told apart by it on a few sites.
	ext := strings.ToLower(filepath.Ext(u.Path))
	if slices.Contains([]string{".mp4", ".webm", ".m3u8", ".mov"}, ext) {
		q = nil
	}
	plain := strings.TrimPrefix(u.Host, "www.") + strings.TrimSuffix(u.EscapedPath(), "/")
	if len(q) > 0 {
		plain += "?" + q.Encode()
	}
	return plain
}

// savedBefore finds an earlier download that still exists.
func savedBefore(match func(Entry) bool) *Entry {
	list := readHistory()
	for i := len(list) - 1; i >= 0; i-- {
		if e := &list[i]; e.Files == 0 && match(*e) {
			if _, err := os.Stat(e.Path); err == nil {
				return e
			}
		}
	}
	return nil
}

func already(req *Request) (Status, bool) {
	keys := keysOf(req)
	if req.Again || !req.History || len(keys) == 0 {
		return Status{}, false
	}
	e := savedBefore(func(e Entry) bool {
		return slices.ContainsFunc(e.Keys, func(k string) bool { return slices.Contains(keys, k) })
	})
	if e == nil {
		return Status{}, false
	}
	return Status{ID: req.ID, State: "have", Title: "You already saved this",
		Text: fmt.Sprintf("%s, in %s since %s", filepath.Base(e.Path), filepath.Base(filepath.Dir(e.Path)), time.Unix(e.Time, 0).Format("2 January 2006")),
		Path: e.Path, Actions: []string{"again", "open", "show"}}, true
}

// pictureHash identifies a picture by its content, wherever it came from.
func pictureHash(path string) string {
	st, err := os.Stat(path)
	if err != nil || st.Size() > 100<<20 || slices.Contains(mediaFiles[:slices.Index(mediaFiles, ".jpg")], strings.ToLower(filepath.Ext(path))) {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

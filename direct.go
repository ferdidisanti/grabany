package main

// Saving media whose address is already known, without yt-dlp.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	errPlaylist = errors.New("playlist")
	errOther    = errors.New("that is another video on the page")
	errNotMedia = errors.New("the site didn't send a video")
)

// videoExt goes by content, like mediaExt.
func videoExt(b []byte) string {
	if len(b) >= 12 {
		switch string(b[4:8]) {
		case "ftyp":
			if string(b[8:12]) == "qt  " {
				return ".mov"
			}
			if e := mediaExt(b); e != "" {
				return e
			}
			return ".mp4"
		case "moov", "mdat", "wide", "free":
			return ".mp4"
		}
	}
	switch {
	case bytes.HasPrefix(b, []byte("\x1aE\xdf\xa3")):
		if bytes.Contains(b[:min(len(b), 64)], []byte("matroska")) {
			return ".mkv"
		}
		return ".webm"
	case bytes.HasPrefix(b, []byte("GIF8")):
		return ".gif"
	}
	return ""
}

// fetchDirect downloads the attempt's file or stream into dir.
func fetchDirect(ctx context.Context, req *Request, a Attempt, dir string, progress func(done, total int64)) (string, error) {
	sum := sha256.Sum256([]byte(a.Kind + " " + a.URL))
	dir = filepath.Join(dir, fmt.Sprintf("direct-%x", sum[:8])) // the same each time, to go on with it later
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	// As everywhere: without your login first.
	path, err := fetchWith(ctx, req, a, dir, nil, progress)
	var status statusError
	if errors.As(err, &status) && status.refused() {
		if cookies := req.login.cookies(ctx); len(cookies) > 0 {
			path, err = fetchWith(ctx, req, a, dir, cookieJar(cookies), progress)
		}
	}
	return path, err
}

func fetchWith(ctx context.Context, req *Request, a Attempt, dir string, jar http.CookieJar, progress func(done, total int64)) (string, error) {
	stream := func() (string, error) {
		f := newFetcher(transport, jar, req.UserAgent, a.Referer)
		f.progress = progress
		f.maxHeight = float64(req.MaxHeight)
		return f.saveStream(ctx, a.URL, a.Duration, dir)
	}
	if a.Kind == "stream" || strings.Contains(a.URL, ".m3u8") {
		return stream()
	}
	tmp := filepath.Join(dir, "file")
	file, err := os.OpenFile(tmp, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return "", err
	}
	f := newFetcher(separate, jar, req.UserAgent, a.Referer)
	f.progress = progress
	ext := ""
	f.check = func(first []byte) error {
		if bytes.HasPrefix(first, []byte("#EXTM3U")) {
			return errPlaylist
		}
		if ext = videoExt(first); ext == "" {
			return errNotMedia
		}
		return nil
	}
	err = f.save(ctx, a.URL, file)
	if cerr := file.Close(); err == nil {
		err = cerr
	}
	if err == errPlaylist {
		return stream()
	}
	if err != nil {
		return "", err
	}
	if a.Duration > 0 {
		if d := duration(ctx, tmp); d > 0 && math.Abs(d-a.Duration) > 2+a.Duration*0.02 {
			return "", errOther
		}
	}
	return tmp + ext, os.Rename(tmp, tmp+ext)
}

// duration is a file's length in seconds, or 0 if unknown.
func duration(ctx context.Context, path string) float64 {
	cmd := exec.CommandContext(ctx, toolPath("ffprobe"), "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", path)
	hideWindow(cmd)
	out, _ := cmd.Output()
	d, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	return d
}

// keep moves a finished file to the folder it is meant for.
func keep(path string, req *Request, a Attempt) (string, error) {
	name := imageName(a.URL, a.Name)
	if a.Name != "" && (a.Kind == "stream" || strings.Contains(a.URL, ".m3u8")) {
		name = imageName("", a.Name) // a stream's address says nothing
	}
	dst, file, err := newFile(saveDir(req), name, filepath.Ext(path))
	if err != nil {
		return "", err
	}
	file.Close()
	if os.Rename(path, dst) == nil { // over the empty file just made
		return dst, nil
	}
	if err := copyFile(path, dst); err != nil { // another drive
		os.Remove(dst)
		return "", err
	}
	return dst, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// newFile creates a file that didn't exist yet, adding a number to the name if needed.
func newFile(dir, name, ext string) (string, *os.File, error) {
	for i := 1; ; i++ {
		file := name + ext
		if i > 1 {
			file = fmt.Sprintf("%s (%d)%s", name, i, ext)
		}
		dst := filepath.Join(dir, file)
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, os.ErrExist) && i < 1000 {
			continue // never overwrite
		}
		return dst, f, err
	}
}

// savedPicture is the picture as shown, which the original may replace.
type savedPicture struct {
	path string
	size int64
	time time.Time
}

func remember(path string) *savedPicture {
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return &savedPicture{path, st.Size(), st.ModTime()}
}

var numbered = regexp.MustCompile(` \(\d+\)$`)

// replaceWith removes the shown picture now that something better is at path.
// If you have changed or moved it in the meantime, both are kept.
func (s *savedPicture) replaceWith(path string) string {
	if path == s.path {
		return path // nothing better was found
	}
	st, err := os.Stat(s.path)
	if err != nil || st.Size() != s.size || !st.ModTime().Equal(s.time) {
		return path
	}
	if sameContent(path, s.path) {
		os.Remove(path)
		return s.path
	}
	if os.Remove(s.path) != nil {
		return path // open in another program
	}
	ext := filepath.Ext(path)
	if numbered.ReplaceAllString(strings.TrimSuffix(path, ext), "")+ext == s.path && os.Rename(path, s.path) == nil {
		return s.path
	}
	return path
}

func sameContent(a, b string) bool {
	x, err1 := os.ReadFile(a)
	y, err2 := os.ReadFile(b)
	return err1 == nil && err2 == nil && sha256.Sum256(x) == sha256.Sum256(y)
}

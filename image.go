package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const maxImage = 300 << 20

// saveImage saves the first of the attempt's addresses (best quality first)
// that really is a picture. Animated GIFs are saved as MP4.
func saveImage(ctx context.Context, req *Request, a Attempt, partial string) (string, error) {
	var firstErr error
	for _, u := range a.URLs {
		data, err := loadImage(ctx, req, u, a.Referer)
		if err == nil {
			ext := mediaExt(data)
			if ext != "" {
				return storeImage(ctx, data, imageName(u, a.Name), ext, partial)
			}
			err = errors.New("the site didn't send a picture")
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil {
		firstErr = errors.New("no usable address")
	}
	return "", fmt.Errorf("Couldn't get that image: %w", firstErr)
}

func loadImage(ctx context.Context, req *Request, u, referer string) ([]byte, error) {
	if strings.HasPrefix(u, "data:") {
		return decodeDataURL(u)
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return nil, errors.New("unsupported address")
	}
	// As with videos: without your login first.
	data, err := fetchImage(ctx, u, referer, req.UserAgent, nil)
	if err != nil && len(req.Cookies) > 0 && ctx.Err() == nil {
		if again, err2 := fetchImage(ctx, u, referer, req.UserAgent, req.Cookies); err2 == nil {
			return again, nil
		}
	}
	return data, err
}

func fetchImage(ctx context.Context, u, referer, userAgent string, cookies []Cookie) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	// Ask for formats every program opens where the site offers a choice.
	r.Header.Set("Accept", "image/png,image/jpeg,image/gif,video/mp4;q=0.9,image/*;q=0.8")
	if userAgent != "" {
		r.Header.Set("User-Agent", userAgent)
	}
	if referer != "" {
		r.Header.Set("Referer", referer)
	}
	resp, err := (&http.Client{Jar: cookieJar(cookies)}).Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("the site answered " + resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImage+1))
	if err == nil && len(data) > maxImage {
		err = errors.New("the file is too large")
	}
	return data, err
}

// cookieJar makes sure each cookie only goes to the site it belongs to.
func cookieJar(cookies []Cookie) http.CookieJar {
	jar, _ := cookiejar.New(nil)
	for _, c := range cookies {
		host := strings.TrimPrefix(c.Domain, ".")
		hc := &http.Cookie{Name: c.Name, Value: c.Value, Path: c.Path, Secure: c.Secure}
		if !c.HostOnly {
			hc.Domain = host
		}
		jar.SetCookies(&url.URL{Scheme: "https", Host: host, Path: "/"}, []*http.Cookie{hc})
	}
	return jar
}

func decodeDataURL(u string) ([]byte, error) {
	head, body, ok := strings.Cut(u, ",")
	if !ok {
		return nil, errors.New("damaged image data")
	}
	text, err := url.PathUnescape(body)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(head, ";base64") {
		return base64.StdEncoding.DecodeString(text)
	}
	return []byte(text), nil
}

// mediaExt goes by content, since addresses and headers are often wrong.
func mediaExt(b []byte) string {
	if len(b) > 12 && string(b[4:8]) == "ftyp" {
		switch string(b[8:12]) {
		case "avif", "avis":
			return ".avif"
		case "heic", "heix", "mif1":
			return ".heic"
		}
	}
	switch t := http.DetectContentType(b); t {
	case "image/jpeg":
		return ".jpg"
	case "image/png", "image/gif", "image/webp", "image/bmp", "video/mp4", "video/webm":
		return "." + path.Base(t)
	case "image/x-icon":
		return ".ico"
	}
	start := strings.ToLower(string(b[:min(len(b), 1024)]))
	if strings.Contains(start, "<svg") && !strings.Contains(start, "<html") {
		return ".svg"
	}
	return ""
}

func animated(b []byte, ext string) bool {
	switch ext {
	case ".gif": // one graphic control block per frame
		return bytes.Count(b, []byte{0x00, 0x21, 0xF9, 0x04}) > 1
	case ".webp":
		return len(b) > 34 && string(b[12:16]) == "VP8X" && b[20]&2 != 0
	}
	return false
}

var badName = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)
var reservedName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)$`)

func imageName(u, fallback string) string {
	name := ""
	if p, err := url.Parse(u); err == nil && p.Scheme != "data" {
		name = path.Base(p.Path)
		// Trim a real extension only, not any dot in the name.
		if e := path.Ext(name); len(e) >= 4 && len(e) <= 5 {
			name = strings.TrimSuffix(name, e)
		}
	}
	for _, n := range []string{name, fallback, "image"} {
		n = strings.Trim(badName.ReplaceAllString(n, "_"), " ._")
		if r := []rune(n); len(r) > 100 {
			n = strings.TrimSpace(string(r[:100]))
		}
		if n != "" && !reservedName.MatchString(n) {
			return n
		}
	}
	return "image"
}

func storeImage(ctx context.Context, data []byte, name, ext, partial string) (string, error) {
	if animated(data, ext) {
		if mp4, err := toMP4(ctx, data, ext, partial); err == nil {
			data, ext = mp4, ".mp4"
		} else if ctx.Err() != nil {
			return "", ctx.Err()
		} // otherwise keep the original animation
	}
	for i := 1; ; i++ {
		file := name + ext
		if i > 1 {
			file = fmt.Sprintf("%s (%d)%s", name, i, ext)
		}
		dst := filepath.Join(downloadsDir(), file)
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, os.ErrExist) && i < 1000 {
			continue // never overwrite
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(dst)
			return "", err
		}
		return dst, nil
	}
}

func toMP4(ctx context.Context, data []byte, ext, partial string) ([]byte, error) {
	in, out := filepath.Join(partial, "in"+ext), filepath.Join(partial, "out.mp4")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, toolPath("ffmpeg"), "-nostdin", "-loglevel", "error", "-y", "-i", in,
		"-vf", "scale=ceil(iw/2)*2:ceil(ih/2)*2", "-c:v", "libx264", "-crf", "18", "-pix_fmt", "yuv420p",
		"-an", "-movflags", "+faststart", out)
	hideWindow(cmd)
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return os.ReadFile(out)
}

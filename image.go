package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
)

const maxImage = 300 << 20

// saveImage saves the first of the attempt's addresses (best quality first)
// that really is a picture, exactly as the site sends it.
func saveImage(ctx context.Context, req *Request, a Attempt) (string, error) {
	// All addresses are tried at once, so one that fails costs no time.
	type result struct {
		data []byte
		err  error
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make([]chan result, len(a.URLs))
	for i, u := range a.URLs {
		results[i] = make(chan result, 1)
		go func() {
			if i >= 3 { // rarely needed
				select {
				case <-ctx.Done():
					return
				case <-time.After(2 * time.Second):
				}
			}
			data, err := loadImage(ctx, req, u, a.Referer)
			results[i] <- result{data, err}
		}()
	}
	var firstErr error
	for i, u := range a.URLs {
		r := <-results[i]
		data, err := r.data, r.err
		if err == nil {
			ext := mediaExt(data)
			if ext != "" {
				return storeImage(saveDir(req), data, imageName(u, a.Name), ext)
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
	var status statusError
	if errors.As(err, &status) && status.refused() {
		if cookies := req.login.cookies(ctx); len(cookies) > 0 {
			if again, err2 := fetchImage(ctx, u, referer, req.UserAgent, cookies); err2 == nil {
				return again, nil
			}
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
	r.Header.Set("Accept", "image/png,image/jpeg,image/gif,image/*;q=0.8")
	if userAgent != "" {
		r.Header.Set("User-Agent", userAgent)
	}
	if referer != "" {
		r.Header.Set("Referer", referer)
	}
	resp, err := (&http.Client{Transport: transport, Jar: cookieJar(cookies)}).Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, statusError(resp.StatusCode)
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

func storeImage(dir string, data []byte, name, ext string) (string, error) {
	dst, f, err := newFile(dir, name, ext)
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

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

func updateStamp() string { return filepath.Join(homeDir(), "tools", "last-update") }

// toolEnv keeps the tools' temporary files and caches inside GrabAny's folder,
// so cancelled downloads and uninstalling leave nothing behind elsewhere.
func toolEnv(tmp string) []string {
	return append(os.Environ(), "TEMP="+tmp, "TMP="+tmp, "TMPDIR="+tmp,
		"DENO_DIR="+filepath.Join(cacheDir(), "deno"))
}

func cacheDir() string { return filepath.Join(homeDir(), "cache") }

func partialDir() string { return filepath.Join(homeDir(), "partial") }

// cleanPartial removes what downloads left behind if the browser was closed on them.
func cleanPartial() {
	os.MkdirAll(partialDir(), 0o755)
	old, _ := os.ReadDir(partialDir())
	for _, d := range old {
		if info, err := d.Info(); err == nil && time.Since(info.ModTime()) > 48*time.Hour {
			os.RemoveAll(filepath.Join(partialDir(), d.Name()))
		}
	}
}

func openLog() {
	log.SetOutput(io.Discard)
	path := filepath.Join(homeDir(), "log.txt")
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if st, err := os.Stat(path); err == nil && st.Size() > 1<<20 {
		flags |= os.O_TRUNC
	}
	if f, err := os.OpenFile(path, flags, 0o600); err == nil {
		log.SetOutput(f)
	}
}

// updateTools lets the tools that depend on websites update themselves.
func updateTools() {
	os.WriteFile(updateStamp(), nil, 0o644)
	os.Chtimes(updateStamp(), time.Now(), time.Now())
	for _, cmd := range []*exec.Cmd{
		exec.Command(toolPath("yt-dlp"), "--ignore-config", "-U"),
		exec.Command(toolPath("gallery-dl"), "--config-ignore", "-U"),
	} {
		hideWindow(cmd)
		cmd.Env = toolEnv(partialDir())
		cmd.Run()
	}
}

// grab works through the attempts until one produces a file.
func grab(ctx context.Context, req *Request, send func(Status)) {
	fail := func(text string) {
		send(Status{ID: req.ID, State: "error", Title: "Download failed", Text: text})
	}
	if _, err := os.Stat(toolPath("yt-dlp")); err != nil {
		fail("The download tools are missing. Run GrabAny.exe again.")
		return
	}

	if err := checkDir(req); err != nil {
		fail(err.Error())
		return
	}

	// Unfinished files stay out of the folder they are meant for.
	partial, err := os.MkdirTemp(partialDir(), "job-")
	if err != nil {
		fail("Can't create a temporary folder: " + err.Error())
		return
	}
	defer os.RemoveAll(partial)
	cookieFile, err := writeCookies(req.Cookies, partial)
	if err != nil {
		log.Print("cookies: ", err)
	}

	reason := ""
	done := func(path string) {
		full := 100.0
		send(Status{ID: req.ID, State: "done", Title: "Saved to " + dirName(req), Text: filepath.Base(path), Percent: &full})
	}
	for _, a := range req.Attempts {
		if a.Kind == "album" {
			saveAlbum(ctx, req, a, cookieFile, partial, send)
			return
		}
		if a.Kind == "gallery" {
			send(Status{ID: req.ID, State: "work", Title: "Looking for the original…"})
			path := saveOriginal(ctx, saveDir(req), a, cookieFile, partial)
			if ctx.Err() != nil {
				return
			}
			if path != "" {
				done(path)
				return
			}
			continue // the picture as shown comes next
		}
		if a.Kind == "image" {
			send(Status{ID: req.ID, State: "work", Title: "Saving image…"})
			path, err := saveImage(ctx, req, a)
			if ctx.Err() != nil {
				return
			}
			if err == nil {
				done(path)
				return
			}
			log.Printf("image %.300q: %v", a.URLs, err)
			reason = err.Error() // an image was clicked, so this matters most
			continue
		}
		if !strings.HasPrefix(a.URL, "http://") && !strings.HasPrefix(a.URL, "https://") {
			continue
		}
		// Go without your login first; use it only when the site insists.
		for _, cookies := range []string{"", cookieFile} {
			path, errText := runYtDlp(ctx, req, a, cookies, partial, send)
			if ctx.Err() != nil {
				return
			}
			if path != "" {
				done(path)
				return
			}
			log.Printf("%s %s (login=%v): %s", a.Kind, a.URL, cookies != "", errText)
			if strings.Contains(errText, "DRM") && !hasImage(req) {
				fail("This video is copy-protected (DRM), so it can't be downloaded.")
				return
			}
			unsupported := errText == "" || strings.Contains(errText, "Unsupported URL") || strings.Contains(errText, "No suitable extractor")
			if !unsupported && reason == "" {
				reason = errText
			}
			if unsupported || cookieFile == "" {
				break // a login wouldn't change this
			}
		}
	}
	if reason == "" {
		reason = "Nothing downloadable was found there. Live streams aren't supported."
	}
	fail(reason)
}

func hasImage(req *Request) bool {
	return slices.ContainsFunc(req.Attempts, func(a Attempt) bool { return a.Kind == "image" })
}

func ytDlpArgs(req *Request, a Attempt, cookies, dir, partial string) []string {
	args := []string{
		"--ignore-config", "--cache-dir", cacheDir(), "--encoding", "utf-8", "--no-colors", "--newline", "--progress",
		"--no-playlist", "--playlist-items", "1",
		"--windows-filenames", "-P", "home:" + dir, "-P", "temp:" + partial, "-o", "%(title).120B [%(id).40B].%(ext)s",
		// Best resolution; at equal quality prefer formats every player opens.
		"-S", "res,fps,vcodec:h264,acodec:aac", "--merge-output-format", "mp4/mkv",
		"--ffmpeg-location", filepath.Dir(toolPath("ffmpeg")),
		"--js-runtimes", "deno:" + toolPath("deno"),
		"--progress-template", "download:CG-PROGRESS|%(progress._percent_str)s|%(progress._speed_str)s|%(progress._eta_str)s",
		"--print", "before_dl:CG-TITLE|%(title)s",
		"--print", "after_move:CG-DONE|%(filepath)s",
		"--socket-timeout", "20",
		"-N", "8", // parts of a stream to fetch at the same time
		"--extractor-args", "generic:impersonate",
	}
	filter := "!is_live"
	if a.Duration > 0 {
		margin := 2 + a.Duration*0.02
		filter += fmt.Sprintf(" & duration>?%.0f & duration<?%.0f", a.Duration-margin, a.Duration+margin)
	}
	if a.Single {
		filter += " & !playlist_id"
	}
	args = append(args, "--match-filters", filter)
	if a.Kind == "site" {
		args = append(args, "--use-extractors", "default,-generic")
	}
	if a.Referer != "" && a.Referer != a.URL {
		args = append(args, "--add-headers", "Referer:"+a.Referer)
	}
	if a.Kind == "direct" && req.UserAgent != "" {
		args = append(args, "--user-agent", req.UserAgent)
	}
	if cookies != "" {
		args = append(args, "--cookies", cookies)
	}
	return append(args, "--", a.URL)
}

// runYtDlp returns the saved file, or the reason there is none.
func runYtDlp(ctx context.Context, req *Request, a Attempt, cookies, partial string, send func(Status)) (path, errText string) {
	cmd := exec.CommandContext(ctx, toolPath("yt-dlp"), ytDlpArgs(req, a, cookies, saveDir(req), partial)...)
	hideWindow(cmd)
	cmd.Cancel = func() error { return killTree(cmd.Process) }
	cmd.Env = toolEnv(partial)
	cmd.WaitDelay = 5 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err.Error()
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", err.Error()
	}

	title := ""
	var last time.Time
	sc := bufio.NewScanner(stdout)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		tag, rest, _ := strings.Cut(strings.TrimSpace(sc.Text()), "|")
		switch tag {
		case "CG-TITLE":
			title = rest
			send(Status{ID: req.ID, State: "work", Title: title, Text: "Starting…"})
		case "CG-DONE":
			path = rest
		case "CG-PROGRESS":
			f := strings.Split(rest, "|")
			pct, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(f[0]), "%"), 64)
			if err != nil || len(f) < 3 || time.Since(last) < 200*time.Millisecond && pct < 100 {
				continue
			}
			last = time.Now()
			text := fmt.Sprintf("%.0f%%", pct)
			if speed := strings.TrimSpace(f[1]); speed != "" && !strings.Contains(speed, "N/A") && !strings.Contains(speed, "Unknown") {
				text += " · " + speed
			}
			if eta := strings.TrimSpace(f[2]); eta != "" && !strings.Contains(eta, "NA") && !strings.Contains(eta, "Unknown") {
				text += " · " + eta + " left"
			}
			if pct >= 100 {
				text = "Finishing…"
			}
			send(Status{ID: req.ID, State: "work", Title: title, Text: text, Percent: &pct})
		}
	}
	io.Copy(io.Discard, stdout)
	waitErr := cmd.Wait()
	if path != "" {
		return path, ""
	}
	errText = lastError(stderr.String())
	if errText == "" && waitErr != nil {
		errText = "yt-dlp stopped: " + waitErr.Error()
	}
	return "", errText
}

var errPrefix = regexp.MustCompile(`^ERROR:\s*(\[[^\]]+\]\s*)?`)

func lastError(stderr string) string {
	out := ""
	for _, line := range strings.Split(stderr, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "ERROR:") {
			out = errPrefix.ReplaceAllString(line, "")
		}
	}
	// Drop yt-dlp's command-line advice, which means nothing in a browser.
	for _, cut := range []string{"; please report", " Use --", ". See  http", ". Also see"} {
		if i := strings.Index(out, cut); i > 0 {
			out = out[:i]
		}
	}
	if r := []rune(out); len(r) > 220 {
		out = string(r[:220]) + "…"
	}
	return out
}

// writeCookies saves cookies in the format yt-dlp reads. The caller deletes dir.
func writeCookies(cookies []Cookie, dir string) (string, error) {
	if len(cookies) == 0 {
		return "", nil
	}
	f, err := os.CreateTemp(dir, "cookies-*.txt") // readable only by this user
	if err != nil {
		return "", err
	}
	defer f.Close()
	yes := map[bool]string{true: "TRUE", false: "FALSE"}
	fmt.Fprintln(f, "# Netscape HTTP Cookie File")
	for _, c := range cookies {
		if strings.ContainsAny(c.Domain+c.Path+c.Name+c.Value, "\t\r\n") {
			continue
		}
		fmt.Fprintf(f, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", c.Domain, yes[!c.HostOnly], c.Path, yes[c.Secure], c.Expires, c.Name, c.Value)
	}
	return f.Name(), nil
}

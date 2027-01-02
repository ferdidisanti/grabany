package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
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

// cleanPartial removes what downloads left behind, except those that can go on (see jobs.go).
func cleanPartial() {
	os.MkdirAll(partialDir(), 0o755)
	old, _ := os.ReadDir(partialDir())
	for _, d := range old {
		dir := filepath.Join(partialDir(), d.Name())
		if strings.HasPrefix(d.Name(), "job-") {
			// A lock can only be had if the program that made the folder is gone.
			f, err := lockFile(filepath.Join(dir, "lock"))
			if err != nil {
				continue
			}
			dropCookies(dir)
			_, err = os.Stat(filepath.Join(dir, "job.json"))
			s := readState(dir)
			info, _ := os.Stat(filepath.Join(dir, "state.json"))
			f.Close()
			if err != nil || s.State == "saved" || s.State == "failed" && info != nil && time.Since(info.ModTime()) > keepFailed {
				os.RemoveAll(dir)
			}
		} else if info, err := d.Info(); err == nil && time.Since(info.ModTime()) > 48*time.Hour {
			os.RemoveAll(dir)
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
	openLog()
	os.WriteFile(updateStamp(), nil, 0o644)
	os.Chtimes(updateStamp(), time.Now(), time.Now())
	if runtime.GOOS == "windows" {
		if err := getYtDlp(); err != nil {
			log.Print("updating yt-dlp: ", err)
		}
	}
	cmd := exec.Command(toolPath("gallery-dl"), "--config-ignore", "-U")
	hideWindow(cmd)
	cmd.Env = toolEnv(partialDir())
	cmd.Run()
}

// grab works through the attempts until one produces a file. Unfinished files are kept in
// partial, out of the folder they are meant for.
func grab(ctx context.Context, req *Request, partial string, send func(Status)) {
	fail := func(text string) {
		send(Status{ID: req.ID, State: "error", Title: "Download failed", Text: text, Actions: []string{"retry"}})
	}
	if _, err := os.Stat(toolPath("yt-dlp")); err != nil {
		fail("The download tools are missing. Run GrabAny.exe again.")
		return
	}

	if err := checkDir(req); err != nil {
		fail(err.Error())
		return
	}

	if s, yes := already(req); yes {
		send(s)
		return
	}

	before := filesIn(saveDir(req))
	reason, blame := "", ""
	var shown *savedPicture
	var found Source // what yt-dlp says about it
	recorded := false
	done := func(path string) {
		if shown != nil {
			path = shown.replaceWith(path)
		}
		recorded = true
		full := 100.0
		s := Status{ID: req.ID, State: "done", Title: "Saved to " + dirName(req), Text: filepath.Base(path), Percent: &full,
			Path: path, Actions: fileButtons}
		if before[filepath.Base(path)] && filepath.Dir(path) == saveDir(req) { // yt-dlp doesn't download again what is there
			s.Title, s.Actions = "You already have this in "+dirName(req), []string{"open", "show"}
		} else {
			if hash := pictureHash(path); hash != "" && req.History {
				if e := savedBefore(func(e Entry) bool { return e.Hash == hash && e.Path != path }); e != nil {
					s.Title = "Saved. You also have it in " + filepath.Base(filepath.Dir(e.Path))
				}
			}
			record(req, path, 0, found)
		}
		send(s)
	}
	progress := func(title string) func(done, total int64) {
		speed := speedometer()
		return func(done, total int64) {
			if total <= 0 || done <= 0 {
				return
			}
			pct := min(float64(done)*100/float64(total), 100)
			rate, left := speed(done, total)
			send(Status{ID: req.ID, State: "work", Title: title, Text: progressText(pct, rate, left), Percent: &pct})
		}
	}

	defer func() {
		if shown != nil && !recorded { // cancelled while looking for the original
			record(req, shown.path, 0, Source{})
		}
	}()

	attempts := req.Attempts
	if req.Audio || len(req.Subtitles) > 0 { // yt-dlp finds the separate sound and the subtitles
		attempts = slices.DeleteFunc(slices.Clone(attempts), func(a Attempt) bool { return a.Kind == "stream" })
	}
	// A picture is saved as shown right away; looking for something better comes after.
	if i := slices.IndexFunc(attempts, func(a Attempt) bool { return a.Kind == "image" }); i > 0 &&
		!slices.ContainsFunc(attempts, func(a Attempt) bool { return a.Kind == "page" }) {
		if path, err := saveImage(ctx, req, attempts[i]); err == nil {
			shown = remember(path)
		}
		if ctx.Err() != nil {
			return
		}
		if shown != nil {
			full := 100.0
			send(Status{ID: req.ID, State: "saved", Title: "Saved to " + dirName(req),
				Text: filepath.Base(shown.path) + " · Looking for the original…", Percent: &full})
			attempts = attempts[:i]
			all := send
			send = func(s Status) {
				if s.State != "work" || s.Percent != nil {
					all(s)
				}
			}
		}
	}

	// The video file of the page itself is fetched while yt-dlp finds out whether it knows the site.
	var early *earlyFetch
	defer func() {
		if early != nil {
			early.cancel()
			<-early.finished // it writes into the folder that may be about to be deleted
		}
	}()

	for i, a := range attempts {
		if a.Kind == "album" {
			saveAlbum(ctx, req, a, partial, send)
			return
		}
		if a.Kind == "gallery" {
			send(Status{ID: req.ID, State: "work", Title: "Looking for the original…"})
			path := saveOriginal(ctx, saveDir(req), a, req.login, partial)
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
			reason, blame = err.Error(), a.Referer // an image was clicked, so this matters most
			continue
		}
		if !strings.HasPrefix(a.URL, "http://") && !strings.HasPrefix(a.URL, "https://") {
			continue
		}
		if a.Kind == "direct" || a.Kind == "stream" {
			var path string
			var err error
			if early != nil && early.url == a.URL {
				early.show.Store(true)
				<-early.finished
				path, err = early.path, early.err
			} else {
				path, err = fetchDirect(ctx, req, a, partial, progress("Downloading…"))
			}
			if ctx.Err() != nil {
				return
			}
			if err == nil && req.Audio {
				if path, err = soundOf(ctx, path); err == errNoSound {
					send(failed(req.ID, explain(err.Error(), a.URL)))
					return
				}
			}
			if err == nil {
				if path, err = keep(path, req, a); err == nil {
					done(path)
					return
				}
			}
			log.Printf("%s %s: %v", a.Kind, a.URL, err)
			if a.Kind == "stream" {
				continue
			}
		}
		if a.Kind == "site" && early == nil {
			if j := slices.IndexFunc(attempts[i:], func(a Attempt) bool { return a.Kind == "direct" }); j > 0 &&
				(attempts[i+j].Duration == 0 || strings.Contains(attempts[i+j].URL, ".m3u8")) { // a stream's length is checked before fetching it
				early = startEarly(ctx, req, attempts[i+j], partial, progress("Downloading…"))
			}
		}
		// Go without your login first; use it only when the site insists.
		cookies := ""
		for try := range 2 {
			if try > 0 {
				if cookies = req.login.cookieFile(ctx, partial); cookies == "" {
					break
				}
			}
			path, errText := runYtDlp(ctx, req, a, cookies, partial, curlPath(), &found, func(s Status) {
				if early != nil && a.Kind == "site" {
					early.cancel() // yt-dlp knows the site, and finds the best version
				}
				send(s)
			})
			if strings.Contains(errText, "curl exited") && ctx.Err() == nil {
				log.Printf("%s %s: fast download failed", a.Kind, a.URL)
				path, errText = runYtDlp(ctx, req, a, cookies, partial, "", &found, send)
			}
			if strings.Contains(errText, "subtitle") && len(req.Subtitles) > 0 && ctx.Err() == nil { // better without than not at all
				log.Printf("%s %s: %s", a.Kind, a.URL, errText)
				plain := *req
				plain.Subtitles = nil
				path, errText = runYtDlp(ctx, &plain, a, cookies, partial, curlPath(), &found, send)
			}
			if ctx.Err() != nil {
				return
			}
			if path != "" {
				done(path)
				return
			}
			log.Printf("%s %s (login=%v): %s", a.Kind, a.URL, cookies != "", errText)
			if strings.Contains(errText, "DRM") && !hasImage(req) {
				send(failed(req.ID, explain(errText, a.URL)))
				return
			}
			unsupported := errText == "" || strings.Contains(errText, "Unsupported URL") || strings.Contains(errText, "No suitable extractor")
			if !unsupported && reason == "" {
				reason, blame = errText, a.URL
			}
			if unsupported {
				break // a login wouldn't change this
			}
		}
	}
	if shown != nil {
		done(shown.path)
		return
	}
	if reason == "" {
		send(failed(req.ID, failure{"Nothing to save there", "GrabAny found no video, image or GIF it can save. Live streams aren't supported.", true}))
		return
	}
	send(failed(req.ID, req.login.hint(explain(reason, blame))))
}

func failed(id string, f failure) Status {
	s := Status{ID: id, State: "error", Title: f.title, Text: f.text}
	if f.again {
		s.Actions = []string{"retry"}
	}
	return s
}

// earlyFetch is a download that started before it was certain to be needed.
type earlyFetch struct {
	url      string
	cancel   func()
	show     atomic.Bool // whether its progress is shown
	finished chan struct{}
	path     string
	err      error
}

func startEarly(ctx context.Context, req *Request, a Attempt, dir string, progress func(done, total int64)) *earlyFetch {
	ctx, cancel := context.WithCancel(ctx)
	e := &earlyFetch{url: a.URL, cancel: cancel, finished: make(chan struct{})}
	go func() {
		defer close(e.finished)
		e.path, e.err = fetchDirect(ctx, req, a, dir, func(done, total int64) {
			if e.show.Load() {
				progress(done, total)
			}
		})
	}()
	return e
}

func progressText(pct float64, rate, left string) string {
	if pct >= 100 {
		return "Finishing…"
	}
	text := fmt.Sprintf("%.0f%%", pct)
	if rate != "" && !strings.Contains(rate, "N/A") && !strings.Contains(rate, "Unknown") {
		text += " · " + rate
	}
	if left != "" && !strings.Contains(left, "NA") && !strings.Contains(left, "Unknown") {
		text += " · " + left + " left"
	}
	return text
}

func hasImage(req *Request) bool {
	return slices.ContainsFunc(req.Attempts, func(a Attempt) bool { return a.Kind == "image" })
}

func ytDlpArgs(req *Request, a Attempt, cookies, dir, partial, curl string) []string {
	args := []string{
		"--ignore-config", "--cache-dir", cacheDir(), "--encoding", "utf-8", "--no-colors", "--newline", "--progress",
		"--no-playlist", "--playlist-items", "1",
		"--windows-filenames", "-P", "home:" + dir, "-P", "temp:" + partial, "-o", "%(title).120B [%(id).40B].%(ext)s",
		"--ffmpeg-location", filepath.Dir(toolPath("ffmpeg")),
		"--js-runtimes", "deno:" + toolPath("deno"),
		"--progress-template", "download:CG-PROGRESS|%(progress._percent_str)s|%(progress._speed_str)s|%(progress._eta_str)s",
		"--print", "before_dl:CG-TITLE|%(title)s",
		"--print", "before_dl:CG-INFO|%(.{webpage_url,title,uploader,channel})j",
		"--print", "after_move:CG-DONE|%(filepath)s",
		"--socket-timeout", "20",
		"-N", "16", // parts of a stream to fetch at the same time
		"--extractor-args", "generic:impersonate",
	}
	if req.Audio {
		args = append(args, "-f", "ba/b", "-x", "--audio-format", "mp3", "--audio-quality", "0", "--embed-metadata")
	} else {
		res := "res"
		if req.MaxHeight > 0 {
			res = fmt.Sprintf("res:%d", req.MaxHeight)
		}
		// Best resolution; at equal quality prefer formats every player opens.
		args = append(args, "-S", res+",fps,vcodec:h264,acodec:aac", "--merge-output-format", "mp4/mkv")
		if langs := subtitleLanguages(req.Subtitles); langs != "" {
			args = append(args, "--embed-subs", "--sub-langs", langs)
		}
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
	if curl != "" {
		args = append(args, "--downloader", "http:"+curl)
	}
	return append(args, a.URL) // no "--": it would end the options given when yt-dlp was started
}

// runYtDlp returns the saved file, or the reason there is none.
func runYtDlp(ctx context.Context, req *Request, a Attempt, cookies, partial, curl string, found *Source, send func(Status)) (path, errText string) {
	w, err := takeYtDlp()
	if err != nil {
		return "", err.Error()
	}
	defer w.stop()
	defer context.AfterFunc(ctx, w.kill)()
	if err := w.begin(ytDlpArgs(req, a, cookies, saveDir(req), partial, curl)); err != nil {
		return "", err.Error()
	}
	var stderr strings.Builder
	read := make(chan struct{})
	go func() { io.Copy(&stderr, w.stderr); close(read) }()

	title := ""
	var last time.Time
	sc := bufio.NewScanner(w.stdout)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		tag, rest, _ := strings.Cut(strings.TrimSpace(sc.Text()), "|")
		switch tag {
		case "CG-TITLE":
			title = rest
			send(Status{ID: req.ID, State: "work", Title: title, Text: "Starting…"})
		case "CG-INFO":
			var info struct {
				Page              string `json:"webpage_url"`
				Title             string
				Uploader, Channel string
			}
			if json.Unmarshal([]byte(rest), &info) == nil && a.Kind != "direct" {
				*found = Source{info.Page, info.Title, cmp.Or(info.Channel, info.Uploader)}
			}
		case "CG-DONE":
			path = rest
		case "CG-PROGRESS":
			f := strings.Split(rest, "|")
			pct, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(f[0]), "%"), 64)
			if err != nil || len(f) < 3 || time.Since(last) < 200*time.Millisecond && pct < 100 {
				continue
			}
			last = time.Now()
			text := progressText(pct, strings.TrimSpace(f[1]), strings.TrimSpace(f[2]))
			send(Status{ID: req.ID, State: "work", Title: title, Text: text, Percent: &pct})
		}
	}
	io.Copy(io.Discard, w.stdout)
	<-read
	waitErr := w.cmd.Wait()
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

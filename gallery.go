package main

// Finding originals and saving albums with gallery-dl.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

// How long to look for a picture's original before saving the one on screen.
const searchTime = 20 * time.Second

const maxAlbum = 200 // enough for nearly any post, without copying a whole profile

func galleryCache() string { return filepath.Join(cacheDir(), "gallery-dl.sqlite3") }

func galleryCmd(ctx context.Context, cookies, tmp string, args ...string) *exec.Cmd {
	base := []string{"--config-ignore", "-o", "cache.file=" + galleryCache()}
	if cookies != "" {
		base = append(base, "--cookies", cookies)
	}
	os.MkdirAll(cacheDir(), 0o755)
	cmd := exec.CommandContext(ctx, toolPath("gallery-dl"), append(base, args...)...)
	hideWindow(cmd)
	cmd.Cancel = func() error { return killTree(cmd.Process) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = toolEnv(tmp)
	return cmd
}

// ---------- which sites it knows ----------

var hostsMu sync.Mutex

// gallerySite reports whether gallery-dl supports the address's site. The list
// is made once per gallery-dl version, as starting it takes a moment.
func gallerySite(ctx context.Context, address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	hostsMu.Lock()
	defer hostsMu.Unlock()
	exe, err := os.Stat(toolPath("gallery-dl"))
	if err != nil {
		return false
	}
	file := filepath.Join(cacheDir(), "gallery-sites.txt")
	if st, err := os.Stat(file); err != nil || st.ModTime().Before(exe.ModTime()) {
		out, err := galleryCmd(ctx, "", partialDir(), "--list-extractors").Output()
		if err != nil {
			log.Print("gallery-dl sites: ", err)
			return false
		}
		if os.WriteFile(file, []byte(strings.Join(parseSites(string(out)), "\n")), 0o644) != nil {
			return false
		}
	}
	list, _ := os.ReadFile(file)
	return siteListed(strings.Split(string(list), "\n"), u.Hostname())
}

// parseSites takes the hosts from the example addresses gallery-dl prints.
// "USER.example.com" becomes "*.example.com".
func parseSites(text string) (sites []string) {
	category := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if c, ok := strings.CutPrefix(line, "Category: "); ok {
			category, _, _ = strings.Cut(c, " ")
		}
		example, ok := strings.CutPrefix(line, "Example : ")
		if !ok || category == "directlink" || !strings.HasPrefix(example, "http") {
			continue
		}
		u, err := url.Parse(example)
		if err != nil {
			continue
		}
		host := strings.TrimPrefix(u.Hostname(), "www.")
		if label, rest, ok := strings.Cut(host, "."); ok && strings.IndexFunc(label, unicode.IsLower) < 0 && strings.IndexFunc(label, unicode.IsUpper) >= 0 {
			host = "*." + rest
		}
		sites = append(sites, host)
	}
	return sites
}

func siteListed(sites []string, host string) bool {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	for _, s := range sites {
		if suffix, wild := strings.CutPrefix(s, "*"); s != "" && (host == s || wild && strings.HasSuffix(host, suffix)) {
			return true
		}
	}
	return false
}

// ---------- the original of one clicked picture ----------

type galleryItem struct {
	url  string
	meta map[string]any
}

// saveOriginal finds the clicked picture in the post it belongs to and saves
// the original. It returns "" if it can't be sure which picture was meant.
func saveOriginal(ctx context.Context, dir string, a Attempt, login *login, tmp string) string {
	search, cancel := context.WithTimeout(ctx, searchTime)
	defer cancel()
	for _, post := range a.URLs {
		if !gallerySite(ctx, post) {
			continue
		}
		c := ""
		for try := range 2 {
			if try > 0 {
				if c = login.cookieFile(ctx, tmp); c == "" {
					break
				}
			}
			items, err := listGallery(search, post, c, tmp)
			if n := pickItem(items, a.Src, a.Ratio, post == a.Link); n > 0 {
				// Usually the address is all that is needed, which saves starting gallery-dl again.
				if data, err := fetchImage(ctx, items[n-1].url, post, "", nil); err == nil {
					if ext := mediaExt(data); ext != "" && !strings.HasPrefix(ext, ".svg") {
						name, _ := items[n-1].meta["filename"].(string)
						if path, err := storeImage(dir, data, imageName(items[n-1].url, name), ext); err == nil {
							return path
						}
					}
				}
				if path, err := fetchItem(ctx, dir, post, n, c, tmp); err == nil {
					return path
				} else {
					log.Printf("gallery-dl %s: %v", post, err)
				}
			}
			if search.Err() != nil {
				log.Printf("gallery-dl %s: stopped looking", post)
				return ""
			}
			if err == nil {
				break // a login wouldn't change this
			}
		}
	}
	return ""
}

func listGallery(ctx context.Context, post, cookies, tmp string) ([]galleryItem, error) {
	out, runErr := galleryCmd(ctx, cookies, tmp, "-j", "-R", "1", "--http-timeout", "10", "--range", "1-50", "--", post).Output()
	var rows [][]json.RawMessage
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, errors.Join(runErr, err)
	}
	var items []galleryItem
	for _, r := range rows {
		var kind int
		if len(r) == 0 || json.Unmarshal(r[0], &kind) != nil {
			continue
		}
		switch {
		case kind < 0:
			return items, fmt.Errorf("gallery-dl: %.300s", bytes.Join(rawTail(r), nil))
		case kind == 3 && len(r) >= 3: // a file
			var it galleryItem
			json.Unmarshal(r[1], &it.url)
			json.Unmarshal(r[2], &it.meta)
			items = append(items, it)
		}
	}
	return items, runErr
}

func rawTail(r []json.RawMessage) (out [][]byte) {
	for _, x := range r[1:] {
		out = append(out, x)
	}
	return out
}

var (
	idPart = regexp.MustCompile(`[A-Za-z0-9]{6,}`)
	// Pixiv numbers the pictures of a post: 12345678_p0, 12345678_p1…
	pagePart = regexp.MustCompile(`\d{6,}_p\d+`)
	sizes    = regexp.MustCompile(`^\d+x\d+$`)
)

// pickItem returns the position (from 1) of the clicked picture, or 0.
func pickItem(items []galleryItem, src string, ratio float64, linked bool) int {
	// Copies of a picture usually share an ID in their address.
	if u, err := url.Parse(src); err == nil {
		for _, id := range append(pagePart.FindAllString(u.Path, -1), idPart.FindAllString(u.Path, -1)...) {
			if !strings.ContainsAny(id, "0123456789") || sizes.MatchString(id) {
				continue
			}
			found, count := 0, 0
			for i, it := range items {
				name, _ := it.meta["filename"].(string)
				if hasID(it.url, id) || hasID(name, id) {
					found, count = i+1, count+1
				}
			}
			if count == 1 {
				return found
			}
		}
	}
	if len(items) != 1 {
		return 0
	}
	if linked {
		return 1 // a thumbnail linking to a post with one picture
	}
	// On the post's own page this could also be a logo, so compare the shape.
	w, _ := items[0].meta["width"].(float64)
	h, _ := items[0].meta["height"].(float64)
	if w > 0 && h > 0 && ratio > 0 && math.Abs(w/h/ratio-1) < 0.03 {
		return 1
	}
	return 0
}

// hasID is strings.Contains, except that _p1 isn't found in _p10.
func hasID(s, id string) bool {
	_, after, ok := strings.Cut(s, id)
	return ok && !(pagePart.MatchString(id) && after != "" && after[0] >= '0' && after[0] <= '9')
}

// animations turns Pixiv's animations, which are a zip of pictures, into videos.
func animations() []string {
	return []string{"--ugoira", "mp4", "-o", "ugoira=true", "-O", "ffmpeg-location=" + toolPath("ffmpeg")}
}

func fetchItem(ctx context.Context, saveTo, post string, n int, cookies, tmp string) (string, error) {
	dir, err := os.MkdirTemp(tmp, "original-")
	if err != nil {
		return "", err
	}
	out, runErr := galleryCmd(ctx, cookies, tmp, append(animations(), "-D", dir, "--windows-filenames", "--range", fmt.Sprint(n), "--", post)...).CombinedOutput()
	files, _ := os.ReadDir(dir)
	if runErr != nil || len(files) != 1 {
		return "", fmt.Errorf("%d files, %v: %.300s", len(files), runErr, out)
	}
	data, err := os.ReadFile(filepath.Join(dir, files[0].Name()))
	if err != nil {
		return "", err
	}
	ext := filepath.Ext(files[0].Name())
	return storeImage(saveTo, data, strings.TrimSuffix(files[0].Name(), ext), ext)
}

// ---------- a whole album ----------

func saveAlbum(ctx context.Context, req *Request, a Attempt, tmp string, send func(Status)) {
	status := func(state, title, text string) {
		s := Status{ID: req.ID, State: state, Title: title, Text: text}
		if state == "error" {
			s.Actions = []string{"retry"}
		}
		send(s)
	}
	if _, err := os.Stat(toolPath("gallery-dl")); err != nil {
		status("error", "Album not saved", "The album tool isn't installed. Run GrabAny.exe again.")
		return
	}
	status("work", "Saving album…", "Looking for pictures…")
	reason, blame := "", ""
	for _, post := range a.URLs {
		post = photoTail.ReplaceAllString(post, "") // the post, not one picture in it
		if !gallerySite(ctx, post) {
			continue
		}
		name := albumName(post)
		dir := filepath.Join(saveDir(req), name)
		postReason := ""
		c := ""
		for try := range 2 {
			if try > 0 {
				if c = req.login.cookieFile(ctx, tmp); c == "" {
					break
				}
			}
			saved, had, errText := runAlbum(ctx, post, dir, c, tmp, func(n int) {
				status("work", "Saving album…", fmt.Sprintf("%d saved", n))
			})
			if ctx.Err() != nil {
				return
			}
			if saved+had > 0 {
				text := fmt.Sprintf("%d files in %s", saved+had, filepath.Join(dirName(req), name))
				if saved+had == 1 {
					text = "1 file in " + filepath.Join(dirName(req), name)
				}
				title := "Album saved"
				switch {
				case errText != "":
					title = "Album saved, but some files failed"
				case saved == 0:
					title = "You already have this album"
				case saved+had >= maxAlbum:
					title = fmt.Sprintf("Saved the first %d files", maxAlbum)
				}
				if saved > 0 {
					record(req, dir, saved+had, Source{Page: post})
				}
				send(Status{ID: req.ID, State: "done", Title: title, Text: text, Path: dir, Actions: []string{"show"}})
				return
			}
			os.Remove(dir) // only if empty
			log.Printf("album %s (login=%v): %s", post, c != "", errText)
			if errText != "" {
				postReason = errText
			}
			if errText == "" {
				break
			}
		}
		if reason == "" { // the clicked post comes first, so its reason counts most
			reason, blame = postReason, post
		}
	}
	if reason == "" {
		reason = "No album was found here, or this site's albums aren't supported."
	}
	if blame != "" && reason != needsPixiv {
		send(failed(req.ID, req.login.hint(explain(reason, blame))))
		return
	}
	status("error", "Album not saved", reason)
}

// runAlbum returns how many files it saved and how many were there already.
func runAlbum(ctx context.Context, post, dir, cookies, tmp string, progress func(int)) (saved, had int, errText string) {
	cmd := galleryCmd(ctx, cookies, tmp, append(animations(), "-D", dir, "--windows-filenames",
		"--range", fmt.Sprintf("1-%d", maxAlbum), "--sleep", "0.2-0.5", "--", post)...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, 0, err.Error()
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return 0, 0, err.Error()
	}
	// One line per file; "# " marks files that were there already.
	for sc := bufio.NewScanner(stdout); sc.Scan(); {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "# ") {
			had++
		} else if line != "" {
			saved++
			progress(saved)
		}
	}
	if err := cmd.Wait(); err != nil {
		errText = galleryError(stderr.String())
	}
	return saved, had, errText
}

const needsPixiv = "Pixiv needs its own login. Click the GrabAny icon in the browser toolbar, then Connect Pixiv."

var galleryErrPrefix = regexp.MustCompile(`^\[[^\]]*\]\[error\]\s*`)

func galleryError(stderr string) string {
	out := "The site didn't answer as expected."
	for _, line := range strings.Split(stderr, "\n") {
		if line = strings.TrimSpace(line); galleryErrPrefix.MatchString(line) {
			out = galleryErrPrefix.ReplaceAllString(line, "")
		}
	}
	if strings.Contains(stderr, "oauth:pixiv") || strings.Contains(stderr, "Invalid refresh token") {
		return needsPixiv
	}
	return out
}

var photoTail = regexp.MustCompile(`/(photo|video)/\d+/?$`)

// albumName is the same each time, so saving an album again only adds what's new.
func albumName(post string) string {
	u, err := url.Parse(post)
	if err != nil {
		return "Album"
	}
	name := strings.TrimPrefix(u.Hostname(), "www.") + " " +
		strings.ReplaceAll(strings.Trim(u.Path, "/"), "/", " ")
	if u.RawQuery != "" {
		name += " " + u.RawQuery
	}
	name = strings.Trim(badName.ReplaceAllString(name, "_"), " ._")
	if r := []rune(name); len(r) > 90 {
		name = strings.TrimRight(string(r[:90]), " ._")
	}
	return name
}

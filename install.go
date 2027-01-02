package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

//go:embed extension
var extensionFiles embed.FS

//go:embed README.md
var readme []byte

type tool struct {
	label, url, sums string
	files            []string // executables to take from a zip; empty = the download is the exe

	// For downloads without a checksum file, GitHub's own record is used instead.
	repo, asset, as string
	optional        bool
	get             func() error // for anything else
}

const gh = "https://github.com/"

var tools = []tool{
	{label: "yt-dlp (video downloader)", get: getYtDlp},
	{label: "gallery-dl (original pictures and albums)",
		repo: "gdl-org/builds", asset: "gallery-dl_windows.exe", as: "gallery-dl.exe", optional: true},
	{label: "Deno (needed for YouTube)",
		url:   gh + "denoland/deno/releases/latest/download/deno-x86_64-pc-windows-msvc.zip",
		sums:  gh + "denoland/deno/releases/latest/download/deno-x86_64-pc-windows-msvc.zip.sha256sum",
		files: []string{"deno.exe"}},
	{label: "FFmpeg (joins video and sound)",
		url:   gh + "yt-dlp/FFmpeg-Builds/releases/latest/download/ffmpeg-master-latest-win64-gpl.zip",
		sums:  gh + "yt-dlp/FFmpeg-Builds/releases/latest/download/checksums.sha256",
		files: []string{"ffmpeg.exe", "ffprobe.exe"}},
}

// version is kept in one place: the extension's manifest.
func version() string {
	var m struct {
		Version string `json:"version"`
	}
	b, _ := extensionFiles.ReadFile("extension/manifest.json")
	json.Unmarshal(b, &m)
	return m.Version
}

func install() error {
	fmt.Print("GrabAny setup\n===============\n\n")
	home, old, err := chooseHome()
	if err != nil {
		return err
	}
	chosenHome = home
	fmt.Printf("Installing in %s\n\n", home)
	updating := isHome(home) && sameDir(registeredHome(), home) // registering is the last step of an installation
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	manifest := filepath.Join(home, "host.json")
	exe := filepath.Join(home, "GrabAny.exe")
	b, _ := json.MarshalIndent(map[string]any{
		"name": hostName, "description": "GrabAny", "path": exe, "type": "stdio",
		"allowed_origins": []string{"chrome-extension://" + extensionID + "/"},
	}, "", "  ")
	if err := os.WriteFile(manifest, b, 0o644); err != nil { // also marks the folder as GrabAny's
		return fmt.Errorf("can't write in this folder; try one in Documents: %w", err)
	}
	if old != "" {
		fmt.Printf("Moving the existing installation from %s\n\n", old)
		if err := moveHome(old, home); err != nil {
			fmt.Printf("      Some old files couldn't be moved or removed (%v).\n      You can delete %s yourself.\n\n", err, old)
		}
	}
	if err := os.MkdirAll(filepath.Join(home, "tools"), 0o755); err != nil {
		return err
	}
	if err := copySelf(home); err != nil {
		return fmt.Errorf("copying the app: %w", err)
	}
	if err := installCurl(exe); err != nil {
		return fmt.Errorf("copying the app: %w", err)
	}
	extDir := filepath.Join(home, "extension")
	if err := writeExtension(extDir); err != nil {
		return fmt.Errorf("writing the extension: %w", err)
	}
	for i, t := range tools {
		fmt.Printf("[%d/%d] %s\n", i+1, len(tools), t.label)
		if err := t.fetch(filepath.Join(home, "tools")); err != nil && t.optional {
			fmt.Println("      skipped:", err)
			fmt.Println("      Everything else works without it. Run GrabAny.exe again later to add it.")
		} else if err != nil {
			return fmt.Errorf("downloading %s: %w", t.label, err)
		}
	}

	if err := registerHost(manifest); err != nil {
		return fmt.Errorf("registering with browsers: %w", err)
	}
	if err := registerApp(home, exe, version()); err != nil {
		return fmt.Errorf("adding GrabAny to Windows' list of apps: %w", err)
	}

	if updating {
		fmt.Printf(`
Updated to version %s. One last step: open  chrome://extensions  in your browser and
click the round reload arrow on GrabAny. Then refresh the pages you have open.
`, version())
		if !sameDir(home, exeDir()) {
			fmt.Println("\nYou can delete the folder you just unzipped; GrabAny doesn't need it.")
		}
		return nil
	}
	fmt.Printf(`
Installed. One last step, which browsers only let you do yourself:

  1. In Chrome, Edge or Brave, type  chrome://extensions  in the address bar.
  2. Turn on "Developer mode".
  3. Click "Load unpacked" and choose this folder:
     %s
     (it has been copied, so you can paste it into the folder box)

Then hold Ctrl + Alt and right-click any video, image or GIF. It lands in your Downloads folder.

Keep this folder: GrabAny runs from it. If you move it, run GrabAny.exe again and repeat step 3.
To remove GrabAny, use "Uninstall GrabAny.exe" in the same folder or Windows Settings > Apps.
`, extDir)
	copyText(extDir)
	return nil
}

// chooseHome returns the folder to install in, and an older installation to move there, if any.
func chooseHome() (home, old string, err error) {
	if home, err = installFolder(exeDir()); err != nil {
		return "", "", err
	}
	if d := registeredHome(); isHome(d) && !sameDir(d, home) && !sameDir(d, oldHome()) {
		fmt.Printf(`GrabAny is already installed in
  %s

Press Enter to update it there, or type M and press Enter to move it to
  %s
> `, d, home)
		answer, _ := stdin.ReadString('\n')
		fmt.Println()
		if !strings.EqualFold(strings.TrimSpace(answer), "m") {
			return d, "", nil
		}
		return home, d, nil
	}
	if d := oldHome(); isHome(d) && !sameDir(d, home) {
		return home, d, nil
	}
	return home, "", nil
}

// copySelf puts the program, its uninstaller (the same program) and the README in home.
func copySelf(home string) error {
	src, err := os.Executable()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	for _, name := range []string{"GrabAny.exe", uninstaller} {
		dst := filepath.Join(home, name)
		if now, err := os.ReadFile(dst); err == nil && bytes.Equal(now, data) {
			continue
		}
		setAside(dst) // a running exe can't be overwritten, but it can be renamed
		if err := os.WriteFile(dst, data, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(home, "README.md"), readme, 0o644)
}

// setAside makes way for a new version of a program that may be running.
func setAside(exe string) {
	old, _ := filepath.Glob(exe + ".*.old")
	for _, o := range append(old, exe+".old") {
		os.Remove(o) // fails for those still running; they go next time
	}
	os.Rename(exe, fmt.Sprintf("%s.%d.old", exe, time.Now().UnixNano()))
}

func writeExtension(dir string) error {
	return fs.WalkDir(extensionFiles, "extension", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out := filepath.Join(dir, strings.TrimPrefix(p, "extension"))
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		b, err := extensionFiles.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(out, b, 0o644)
	})
}

func (t tool) fetch(dir string) error {
	if t.get != nil {
		return t.get()
	}
	want := t.files
	if want == nil {
		want = []string{path.Base(t.url)}
		if t.as != "" {
			want[0] = t.as
		}
	}
	have := true
	for _, f := range want {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			have = false
		}
	}
	if have {
		fmt.Println("      already installed")
		return nil
	}

	url := t.url
	var sum string
	var err error
	if t.repo != "" {
		url, sum, err = githubAsset(t.repo, t.asset)
	} else {
		sum, err = expectedSum(t.sums, path.Base(t.url))
	}
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "download.tmp")
	defer os.Remove(tmp)
	got, err := download(url, tmp)
	if err != nil {
		return err
	}
	if got != sum {
		return errors.New("the file was damaged on the way (checksum mismatch); please try again")
	}
	if t.files == nil {
		return os.Rename(tmp, filepath.Join(dir, want[0]))
	}
	return extract(tmp, dir, want)
}

// githubAsset looks up a file of a repository's latest release and its checksum.
func githubAsset(repo, name string) (url, sum string, err error) {
	resp, err := http.Get("https://api.github.com/repos/" + repo + "/releases/latest")
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", "", errors.New("GitHub answered " + resp.Status)
	}
	return parseRelease(resp.Body, repo, name)
}

func parseRelease(r io.Reader, repo, name string) (url, sum string, err error) {
	var release struct {
		Assets []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
			URL    string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(r, 4<<20)).Decode(&release); err != nil {
		return "", "", err
	}
	for _, a := range release.Assets {
		sum, ok := strings.CutPrefix(a.Digest, "sha256:")
		if a.Name == name && ok && hexSum.MatchString(sum) && strings.HasPrefix(a.URL, gh+repo+"/") {
			return a.URL, strings.ToLower(sum), nil
		}
	}
	return "", "", errors.New("no checksum published for " + name)
}

var hexSum = regexp.MustCompile(`\b[0-9a-fA-F]{64}\b`)

func expectedSum(url, name string) (string, error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != 200 {
		return "", errors.New("checksum: " + resp.Status)
	}
	text := string(b)
	if all := hexSum.FindAllString(text, -1); len(all) == 1 {
		return strings.ToLower(all[0]), nil // file holds a single checksum
	}
	for _, line := range strings.Split(text, "\n") {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && hexSum.MatchString(f[0]) {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", errors.New("no checksum published for " + name)
}

type progress struct{ done, total, shown int64 }

func (p *progress) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	if p.total > 0 && p.done*100/p.total != p.shown {
		p.shown = p.done * 100 / p.total
		fmt.Printf("\r      %d%% of %d MB ", p.shown, p.total>>20)
	}
	return len(b), nil
}

func download(url, dst string) (sum string, err error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", errors.New(resp.Status)
	}
	f, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h, &progress{total: resp.ContentLength}), resp.Body)
	fmt.Println()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return hex.EncodeToString(h.Sum(nil)), err
}

func extract(archive, dir string, names []string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	left := map[string]bool{}
	for _, n := range names {
		left[n] = true
	}
	for _, zf := range z.File {
		name := path.Base(zf.Name)
		if !left[name] || zf.FileInfo().IsDir() {
			continue
		}
		if err := extractOne(zf, filepath.Join(dir, name)); err != nil {
			return err
		}
		delete(left, name)
	}
	if len(left) > 0 {
		return errors.New("the download is missing expected files")
	}
	return nil
}

func extractOne(zf *zip.File, dst string) error {
	r, err := zf.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	f, err := os.Create(dst + ".part")
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(dst+".part", dst)
}

package main

import (
	"archive/zip"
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
)

//go:embed extension
var extensionFiles embed.FS

type tool struct {
	label, url, sums string
	files            []string // executables to take from a zip; empty = the download is the exe
}

const gh = "https://github.com/"

var tools = []tool{
	{"yt-dlp (video downloader)", gh + "yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe",
		gh + "yt-dlp/yt-dlp/releases/latest/download/SHA2-256SUMS", nil},
	{"Deno (needed for YouTube)", gh + "denoland/deno/releases/latest/download/deno-x86_64-pc-windows-msvc.zip",
		gh + "denoland/deno/releases/latest/download/deno-x86_64-pc-windows-msvc.zip.sha256sum", []string{"deno.exe"}},
	{"FFmpeg (joins video and sound)", gh + "yt-dlp/FFmpeg-Builds/releases/latest/download/ffmpeg-master-latest-win64-gpl.zip",
		gh + "yt-dlp/FFmpeg-Builds/releases/latest/download/checksums.sha256", []string{"ffmpeg.exe", "ffprobe.exe"}},
}

func install() error {
	fmt.Print("GrabAny setup\n===============\n\n")
	home := homeDir()
	if err := os.MkdirAll(filepath.Join(home, "tools"), 0o755); err != nil {
		return err
	}
	exe, err := copySelf(home)
	if err != nil {
		return fmt.Errorf("copying the app: %w", err)
	}
	extDir := filepath.Join(home, "extension")
	if err := writeExtension(extDir); err != nil {
		return fmt.Errorf("writing the extension: %w", err)
	}
	for i, t := range tools {
		fmt.Printf("[%d/%d] %s\n", i+1, len(tools), t.label)
		if err := t.fetch(filepath.Join(home, "tools")); err != nil {
			return fmt.Errorf("downloading %s: %w", t.label, err)
		}
	}

	manifest := filepath.Join(home, "host.json")
	b, _ := json.MarshalIndent(map[string]any{
		"name": hostName, "description": "GrabAny", "path": exe, "type": "stdio",
		"allowed_origins": []string{"chrome-extension://" + extensionID + "/"},
	}, "", "  ")
	if err := os.WriteFile(manifest, b, 0o644); err != nil {
		return err
	}
	if err := registerHost(manifest); err != nil {
		return fmt.Errorf("registering with browsers: %w", err)
	}

	fmt.Printf(`
Installed. One last step, which browsers only let you do yourself:

  1. In Chrome, Edge or Brave, type  chrome://extensions  in the address bar.
  2. Turn on "Developer mode".
  3. Click "Load unpacked" and choose this folder:
     %s
     (it has been copied, so you can paste it into the folder box)

Then hold Ctrl + Alt and right-click any video, image or GIF. It lands in your Downloads folder.
`, extDir)
	copyText(extDir)
	return nil
}

func uninstall() error {
	unregisterHost()
	home := homeDir()
	var errs []error
	for _, n := range []string{"tools", "partial", "extension", "host.json", "log.txt", "GrabAny.exe.old"} {
		errs = append(errs, os.RemoveAll(filepath.Join(home, n)))
	}
	fmt.Println("GrabAny is uninstalled. Left for you to do:")
	fmt.Println("  - remove the extension on your browser's extensions page")
	if os.Remove(filepath.Join(home, "GrabAny.exe")) != nil { // a running exe can't delete itself
		fmt.Println("  - after closing this window, delete the folder " + home)
	}
	return errors.Join(errs...)
}

func copySelf(home string) (string, error) {
	src, err := os.Executable()
	if err != nil {
		return "", err
	}
	dst := filepath.Join(home, "GrabAny.exe")
	if a, e1 := os.Stat(src); e1 == nil {
		if b, e2 := os.Stat(dst); e2 == nil && os.SameFile(a, b) {
			return dst, nil
		}
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	// A running exe can't be overwritten, but it can be renamed.
	os.Remove(dst + ".old")
	os.Rename(dst, dst+".old")
	return dst, os.WriteFile(dst, data, 0o755)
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
	want := t.files
	if want == nil {
		want = []string{path.Base(t.url)}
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

	sum, err := expectedSum(t.sums, path.Base(t.url))
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "download.tmp")
	defer os.Remove(tmp)
	got, err := download(t.url, tmp)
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

package main

// Installing and updating yt-dlp. The unpacked version is used: the single .exe
// unpacks itself on every start, which takes longer than many downloads. It
// can't update itself, so that is done here.

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	ytDlpZip  = gh + "yt-dlp/yt-dlp/releases/latest/download/yt-dlp_win.zip"
	ytDlpSums = gh + "yt-dlp/yt-dlp/releases/latest/download/SHA2-256SUMS"
)

func toolsDir() string { return filepath.Join(homeDir(), "tools") }

// ytDlpFolder is the folder of the version in use, or "". Each version has its
// own, as Windows can't replace files that are in use.
func ytDlpFolder() string {
	b, err := os.ReadFile(filepath.Join(toolsDir(), "yt-dlp.current"))
	name := strings.TrimSpace(string(b))
	if err != nil || !strings.HasPrefix(name, "yt-dlp-") || !filepath.IsLocal(name) {
		return ""
	}
	if _, err := os.Stat(filepath.Join(toolsDir(), name, "yt-dlp.exe")); err != nil {
		return ""
	}
	return name
}

// getYtDlp installs the newest yt-dlp unless it is there already.
func getYtDlp() error {
	sum, err := expectedSum(ytDlpSums, "yt-dlp_win.zip")
	if err != nil {
		return err
	}
	name := "yt-dlp-" + sum[:12]
	if ytDlpFolder() == name {
		return nil
	}
	archive := filepath.Join(toolsDir(), "yt-dlp.tmp")
	defer os.Remove(archive)
	got, err := download(ytDlpZip, archive)
	if err != nil {
		return err
	}
	if got != sum {
		return errors.New("the file was damaged on the way (checksum mismatch); please try again")
	}
	dir := filepath.Join(toolsDir(), name)
	os.RemoveAll(dir) // left half done by an interrupted update
	if err := extractAll(archive, dir); err != nil {
		os.RemoveAll(dir)
		return err
	}
	pointer := filepath.Join(toolsDir(), "yt-dlp.current")
	if err := os.WriteFile(pointer+".new", []byte(name), 0o644); err != nil {
		return err
	}
	if err := os.Rename(pointer+".new", pointer); err != nil {
		return err
	}
	// Older versions; any still running are removed next time.
	os.Remove(filepath.Join(toolsDir(), "yt-dlp.exe"))
	old, _ := filepath.Glob(filepath.Join(toolsDir(), "yt-dlp-*"))
	for _, o := range old {
		if filepath.Base(o) == name {
			continue
		}
		// Windows won't delete a running program, so this tells whether it is in use.
		if err := os.Remove(filepath.Join(o, "yt-dlp.exe")); err == nil || errors.Is(err, os.ErrNotExist) {
			os.RemoveAll(o)
		}
	}
	return nil
}

func extractAll(archive, dir string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, zf := range z.File {
		if !filepath.IsLocal(filepath.FromSlash(zf.Name)) {
			return errors.New("unexpected file in the download: " + zf.Name)
		}
		dst := filepath.Join(dir, filepath.FromSlash(zf.Name))
		if zf.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := extractOne(zf, dst); err != nil {
			return err
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "yt-dlp.exe")); err != nil {
		return errors.New("the download is missing expected files")
	}
	return nil
}

// curlPath is this program under the name yt-dlp needs (see runAsCurl), or "".
func curlPath() string {
	p := toolPath("curl")
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

func installCurl(exe string) error {
	p := toolPath("curl")
	setAside(p)
	// Not a link: Windows won't delete a link to a running program, such as the uninstaller.
	src, err := os.Open(exe)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return errors.Join(err, dst.Close())
}

func toolPath(name string) string {
	if runtime.GOOS == "windows" {
		if dir := ytDlpFolder(); name == "yt-dlp" && dir != "" {
			name = filepath.Join(dir, name)
		}
		name += ".exe"
	}
	return filepath.Join(toolsDir(), name)
}

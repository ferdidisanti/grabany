package main

// Starting yt-dlp takes longer than most downloads. So one is started ahead of
// time and waits; it is told what to do through a file once something is clicked.

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type waiting struct {
	cmd            *exec.Cmd
	dir            string // its working and temporary folder
	stdin          io.WriteCloser
	stdout, stderr io.ReadCloser
	kill           func()
}

var (
	warmMu sync.Mutex
	warm   *waiting
	closed bool // the browser is gone
)

func startYtDlp() (*waiting, error) {
	dir, err := os.MkdirTemp(partialDir(), "ytdlp-")
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(toolPath("yt-dlp"), "--ignore-config", "--config-locations", "-")
	hideWindow(cmd)
	cmd.Dir = dir
	cmd.Env = toolEnv(dir)
	w := &waiting{cmd: cmd, dir: dir}
	if w.stdin, err = cmd.StdinPipe(); err == nil {
		if w.stdout, err = cmd.StdoutPipe(); err == nil {
			if w.stderr, err = cmd.StderrPipe(); err == nil {
				err = cmd.Start()
			}
		}
	}
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	w.kill = sync.OnceFunc(func() { killTree(cmd.Process) })
	return w, nil
}

// prepare makes sure a yt-dlp is waiting.
func prepare() {
	warmMu.Lock()
	defer warmMu.Unlock()
	if warm == nil && !closed {
		warm, _ = startYtDlp()
	}
}

// takeYtDlp returns the waiting yt-dlp, or a new one, and starts the next.
func takeYtDlp() (*waiting, error) {
	warmMu.Lock()
	w := warm
	warm = nil
	warmMu.Unlock()
	defer func() { time.AfterFunc(time.Second, prepare) }() // not now, to leave this one all the speed
	if w != nil {
		return w, nil
	}
	return startYtDlp()
}

func dropWarm() {
	warmMu.Lock()
	defer warmMu.Unlock()
	closed = true
	if warm != nil {
		warm.stop()
		warm = nil
	}
}

func (w *waiting) stop() {
	if w.cmd.ProcessState == nil { // not finished by itself
		w.kill()
		w.cmd.Wait()
	}
	os.RemoveAll(w.dir)
}

// begin gives yt-dlp its options. A file, not the pipe, because that is the
// way to be sure it reads folder names in any alphabet correctly.
func (w *waiting) begin(args []string) error {
	var b strings.Builder
	b.WriteString("# coding: utf-8\n")
	for _, a := range args {
		b.WriteString("'" + strings.ReplaceAll(a, "'", `'"'"'`) + "'\n")
	}
	if err := os.WriteFile(filepath.Join(w.dir, "job.conf"), []byte(b.String()), 0o600); err != nil {
		return err
	}
	_, err := io.WriteString(w.stdin, "--config-locations job.conf\n")
	w.stdin.Close()
	return err
}

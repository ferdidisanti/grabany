package main

// Pixiv doesn't accept browser cookies in gallery-dl; it needs its own login.
// gallery-dl makes the login address, the extension opens it in a tab and
// passes back the one-time code Pixiv returns, and gallery-dl exchanges that
// for an access token, which it keeps in its cache. The password is only ever
// typed on Pixiv's own page.

import (
	"bufio"
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const pixivLogin = "https://app-api.pixiv.net/web/v1/login?"

var pixivCode = regexp.MustCompile(`^[A-Za-z0-9._~-]{10,200}$`)

// pixivMark exists while an account is connected.
func pixivMark() string { return filepath.Join(cacheDir(), "pixiv-connected") }

func pixivState() string {
	if _, err := os.Stat(pixivMark()); err != nil {
		return "disconnected"
	}
	return "connected"
}

// pixivConnect must not log or send gallery-dl's output: it contains the token.
func pixivConnect(ctx context.Context, id string, codes <-chan string, send func(Status)) {
	fail := func(text string) {
		send(Status{ID: id, State: "error", Title: "Pixiv not connected", Text: text})
	}
	if _, err := os.Stat(toolPath("gallery-dl")); err != nil {
		fail("gallery-dl isn't installed. Run GrabAny.exe again.")
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	cmd := galleryCmd(ctx, "", partialDir(), "-o", "browser=false", "-o", "input=true", "oauth:pixiv")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		fail(err.Error())
		return
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		fail(err.Error())
		return
	}
	if err := cmd.Start(); err != nil {
		fail(err.Error())
		return
	}
	defer func() { cancel(); cmd.Wait() }()

	out := bufio.NewScanner(stdout)
	address := ""
	for address == "" && out.Scan() {
		if line := strings.TrimSpace(out.Text()); strings.HasPrefix(line, pixivLogin) {
			address = line
		}
	}
	if address == "" {
		fail("gallery-dl didn't give a login address.")
		return
	}
	send(Status{ID: id, State: "open", Text: address})

	select {
	case <-ctx.Done():
		fail("The login wasn't finished in time.")
		return
	case code := <-codes:
		if !pixivCode.MatchString(code) {
			fail("Pixiv sent an unexpected answer.")
			return
		}
		io.WriteString(stdin, code+"\n")
		stdin.Close()
	}
	saved := false
	for out.Scan() {
		saved = saved || strings.Contains(out.Text(), "been cached")
	}
	if !saved {
		log.Print("pixiv: login not accepted")
		fail("Pixiv didn't accept the login. Please try again.")
		return
	}
	os.WriteFile(pixivMark(), nil, 0o600)
	send(Status{ID: id, State: "connected", Title: "Pixiv connected", Text: "You can now save Pixiv originals and albums."})
}

// pixivDisconnect deletes the token from this PC. The whole cache file goes, as
// deleting only the entry leaves the token readable in the file's unused space.
func pixivDisconnect(id string, send func(Status)) {
	for _, end := range []string{"", "-journal", "-wal", "-shm"} {
		if err := os.Remove(galleryCache() + end); err != nil && !os.IsNotExist(err) {
			log.Print("pixiv disconnect: ", err)
			send(Status{ID: id, State: "error", Title: "Pixiv not disconnected",
				Text: "The saved login is in use. Wait for downloads to finish, then try again."})
			return
		}
	}
	os.Remove(pixivMark())
	send(Status{ID: id, State: "disconnected"})
}

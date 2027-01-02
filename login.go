package main

// Borrowing the browser's login, only once a site has refused without it.

import (
	"context"
	"log"
	"regexp"
	"sync"
	"time"
)

// login asks the extension for cookies, at most once per download.
type login struct {
	ask   func()        // sends the question
	reply chan *Request // gets the answer
	once  sync.Once
	list  []Cookie
	off   bool // switched off in the popup

	fileOnce sync.Once
	file     string
}

func newLogin(ask func()) *login { return &login{ask: ask, reply: make(chan *Request, 1)} }

func (l *login) cookies(ctx context.Context) []Cookie {
	if l == nil {
		return nil
	}
	l.once.Do(func() {
		l.ask()
		select {
		case r := <-l.reply:
			l.list, l.off = r.Cookies, r.Off
		case <-ctx.Done():
		case <-time.After(10 * time.Second):
			log.Print("no answer about cookies")
		}
	})
	return l.list
}

// cookieFile is the same in the form the tools read, or "" if there are none.
func (l *login) cookieFile(ctx context.Context, dir string) string {
	if l == nil {
		return ""
	}
	l.fileOnce.Do(func() {
		var err error
		if l.file, err = writeCookies(l.cookies(ctx), dir); err != nil {
			log.Print("cookies: ", err)
		}
	})
	return l.file
}

var mentionsLogin = regexp.MustCompile(`(?i)log(ging)? in to`)

// hint adds why a login wasn't used, if that may be the reason.
func (l *login) hint(f failure) failure {
	if l != nil && l.off && f.again && mentionsLogin.MatchString(f.text) {
		f.text += " \"Use my logins\" is off in the GrabAny popup."
	}
	return f
}

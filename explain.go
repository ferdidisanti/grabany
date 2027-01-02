package main

// Failure messages in plain words. The original wording goes to log.txt.

import (
	"net/url"
	"regexp"
	"strings"
)

type failure struct {
	title, text string
	again       bool // whether trying again could help
}

var failures = []struct {
	match       *regexp.Regexp
	title, text string // SITE is replaced by the site's name
	again       bool
}{
	{words(`drm`), "Copy-protected", "This video is copy-protected (DRM), so it can't be downloaded.", false},
	{words(`no space left|disk full|not enough space|errno 28|winerror 112`), "Your disk is full", "Free up some space, then try again.", true},
	{words(`permission denied|access is denied|errno 13|winerror 5\b`), "Can't write to that folder", "Windows doesn't allow saving there. Choose another folder in the GrabAny popup.", true},
	{words(`confirm you.?re not a bot`), "SITE wants to check you're human", "Open the video on SITE, make sure you're logged in, wait a few minutes and try again.", true},
	{words(`http error 429|too many requests|rate.?limit|\b429\b`), "Too many downloads", "SITE is asking you to slow down. Wait a few minutes, then try again.", true},
	{words(`confirm your age|age.?restricted|inappropriate for some`), "Age-restricted", "Log in to SITE in this browser with an account that may watch it, then try again.", true},
	{words(`available in your (country|location|region)|geo.?restrict|geo.?block|from your location|blocked it in your`), "Not available in your country", "SITE only shows this in certain countries.", false},
	{words(`members.?only|subscribers? only|premium|paid|purchase|rental|join this channel`), "Members only", "This needs a paid membership or subscription on SITE. If you have one, log in to SITE in this browser and try again.", true},
	{words(`private (video|post|account)|is private|protected (tweet|post)|not authorized|friends`), "Private", "Only people the owner allows can see this. If you can, log in to SITE in this browser and try again.", true},
	{words(`log.?in|logged in|sign in|authent|cookies|credentials|unauthorized|\b401\b|nsfw|needed (for|to)`), "Log in first", "SITE only shows this when you're logged in. Log in to SITE in this browser, then try again.", true},
	{words(`will begin in|premieres in|not yet (started|live)|upcoming`), "Not started yet", "This video or stream hasn't started. Try again later.", true},
	{words(`live stream|is live|!is_live|is_live`), "Live stream", "GrabAny can't save a stream while it's live. Try again when it has ended.", true},
	{words(`removed|deleted|no longer available|video unavailable|does not exist|not found|\b404\b|\b410\b|terminated|has been taken down|content isn.?t available`), "Not there anymore", "SITE says this was removed or doesn't exist.", false},
	{words(`getaddrinfo|name resolution|no such host|network is unreachable|no route to host|connection refused|failed to establish`), "Can't reach SITE", "Check your internet connection, then try again.", true},
	{words(`timed? ?out|deadline exceeded|stalled|connection (was )?reset|unexpected eof|incompleteread|broken pipe|forcibly closed|remote end closed`), "The connection broke off", "SITE stopped answering. Try again.", true},
	{words(`no sound in it|unable to obtain file audio codec|does not contain any stream`), "No sound in it", "This video has no sound, and GrabAny is set to save only the sound. Change that under Videos in the GrabAny popup.", false},
	{words(`no video|no media|there.?s no|no formats|didn.?t send a (video|picture)|does not pass filter`), "Nothing to save there", "GrabAny found the page, but no video, image or GIF it can save.", false},
	{words(`\b403\b|forbidden|blocked|access denied`), "SITE refused", "SITE doesn't let GrabAny download this. Logging in to SITE in this browser, or reloading the page, sometimes helps.", true},
	{words(`\b5\d\d\b|internal server error|bad gateway`), "SITE has a problem", "The site itself reported an error. Try again in a few minutes.", true},
}

func words(re string) *regexp.Regexp { return regexp.MustCompile(`(?i)` + re) }

// explain turns what a tool or site said into something to act on.
func explain(raw, address string) failure {
	site := "The site"
	if u, err := url.Parse(address); err == nil && u.Hostname() != "" {
		site = strings.TrimPrefix(u.Hostname(), "www.")
	}
	// Addresses contain words that mean nothing here, such as /login or a number like 404.
	text := links.ReplaceAllString(raw, "")
	for _, f := range failures {
		if f.match.MatchString(text) {
			return failure{strings.ReplaceAll(f.title, "SITE", site), strings.ReplaceAll(f.text, "SITE", site), f.again}
		}
	}
	return failure{"Download failed", "GrabAny couldn't save this from " + site + ". Reload the page and try again. Details are in log.txt.", true}
}

var links = regexp.MustCompile(`https?://\S+`)

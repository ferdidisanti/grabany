package main

import (
	"strings"
	"testing"
)

func TestExplain(t *testing.T) {
	// What yt-dlp, gallery-dl and the sites really say.
	for raw, want := range map[string]string{
		"Sign in to confirm you’re not a bot. Use --cookies-from-browser":                                     "check you're human",
		"Sign in to confirm your age. This video may be inappropriate for some users.":                        "Age-restricted",
		"Private video. Sign in if you've been granted access to this video":                                  "Private",
		"Join this channel to get access to members-only content like this video, and other exclusive perks.": "Members only",
		"The uploader has not made this video available in your country":                                      "country",
		"Video unavailable. This video has been removed by the uploader":                                      "Not there anymore",
		"Requested content is not available, rate-limit reached or login required. Use --cookies":             "Too many",
		"NSFW tweet requires authentication. Use --cookies":                                                   "Log in first",
		"This video is only available for registered users. Use --cookies, --username and --password":         "Log in first",
		"Unable to download webpage: HTTP Error 403: Forbidden (caused by <HTTPError 403: Forbidden>)":        "refused",
		"Unable to download webpage: HTTP Error 404: Not Found (caused by <HTTPError 404: Not Found>)":        "Not there anymore",
		"Unable to download webpage: HTTP Error 500: Internal Server Error":                                   "has a problem",
		"Unable to download webpage: [Errno 11001] getaddrinfo failed":                                        "Can't reach",
		"The read operation timed out":                                      "broke off",
		"No video could be found in this tweet":                             "Nothing to save",
		"[Errno 28] No space left on device":                                "disk is full",
		"This live event will begin in 3 hours.":                            "Not started",
		"This video is DRM protected":                                       "Copy-protected",
		"unable to open for writing: [Errno 13] Permission denied: 'C:\\x'": "Can't write",
		"Couldn't get that image: the site answered 404 Not Found":          "Not there anymore",
		"Unable to extract data at https://a.com/login/404 somehow":         "Download failed",
	} {
		f := explain(raw, "https://www.example.com/v/1")
		if !strings.Contains(f.title, want) {
			t.Errorf("%q\n  gave %q", raw, f.title)
		}
		if strings.Contains(f.title+f.text, "SITE") {
			t.Errorf("SITE left in %q", f.text)
		}
	}
}

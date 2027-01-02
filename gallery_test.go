package main

import (
	"strings"
	"testing"
)

func TestSites(t *testing.T) {
	sites := parseSites(`DeviantartDeviationExtractor
Category: deviantart - Subcategory: deviation
Example : https://www.deviantart.com/USER/art/TITLE-12345

ImgbbUserExtractor
Category: imgbb - Subcategory: user
Example : https://USER.imgbb.com

DirectlinkExtractor
Category: directlink - Subcategory:
Example : https://en.wikipedia.org/static/enwiki.png

Category: oauth - Subcategory: flickr
Example : oauth:flickr
`)
	for host, want := range map[string]bool{
		"www.deviantart.com": true, "deviantart.com": true, "someone.imgbb.com": true,
		"en.wikipedia.org": false, "evildeviantart.com": false, "deviantart.com.evil.test": false, "": false,
	} {
		if got := siteListed(sites, host); got != want {
			t.Errorf("%q: got %v, sites %v", host, got, sites)
		}
	}
}

func TestPickItem(t *testing.T) {
	item := func(url string, w, h float64) galleryItem {
		return galleryItem{url, map[string]any{"width": w, "height": h}}
	}
	album := []galleryItem{item("https://cdn/o/aa11bb22.png", 800, 600), item("https://cdn/o/cc33dd44.png", 800, 600)}
	one := album[:1]
	for name, c := range map[string]struct {
		items  []galleryItem
		src    string
		ratio  float64
		linked bool
		want   int
	}{
		"same id":                  {album, "https://cdn/t/cc33dd44_small.jpg", 1, false, 2},
		"size is not an id":        {album, "https://cdn/1280x720/x.jpg", 1.33, false, 0},
		"several, no id":           {album, "https://cdn/t/thumb.jpg", 1.33, true, 0},
		"thumbnail of a post":      {one, "https://cdn/t/thumb.jpg", 1, true, 1},
		"same shape on own page":   {one, "https://cdn/t/thumb.jpg", 1.333, false, 1},
		"site logo on a post page": {one, "https://cdn/logo.png", 1, false, 0},
		"pixiv page 1, not 10": {[]galleryItem{item("https://i/12345678_p10.png", 1, 1), item("https://i/12345678_p1.png", 1, 1)},
			"https://i/12345678_p1_square1200.jpg", 1, false, 2},
		"nothing": {nil, "https://cdn/t/thumb.jpg", 1, true, 0},
	} {
		if got := pickItem(c.items, c.src, c.ratio, c.linked); got != c.want {
			t.Errorf("%s: got %d, want %d", name, got, c.want)
		}
	}
}

func TestAlbumName(t *testing.T) {
	for in, want := range map[string]string{
		"https://x.com/me/status/12":          "x.com me status 12",
		"https://www.site.com/v?id=1&b=a/../": "site.com v id=1&b=a",
		"https://site.com/../../..\\evil":     "",
	} {
		got := albumName(in)
		if want != "" && got != want {
			t.Errorf("%s: got %q", in, got)
		}
		if strings.ContainsAny(got, `/\:`) || strings.HasPrefix(got, ".") || strings.HasSuffix(got, ".") {
			t.Errorf("unsafe folder name %q", got)
		}
	}
}

func TestParseRelease(t *testing.T) {
	sum := strings.Repeat("a1", 32)
	json := `{"assets":[{"name":"x.exe","digest":"sha256:` + sum + `","browser_download_url":"https://github.com/o/r/releases/download/1/x.exe"},
		{"name":"none.exe","digest":null,"browser_download_url":"https://github.com/o/r/releases/download/1/none.exe"}]}`
	if url, got, err := parseRelease(strings.NewReader(json), "o/r", "x.exe"); err != nil || got != sum || !strings.HasSuffix(url, "/1/x.exe") {
		t.Error(url, got, err)
	}
	for _, c := range [][2]string{{"o/r", "none.exe"}, {"o/r", "other.exe"}, {"evil/r", "x.exe"}} {
		if _, _, err := parseRelease(strings.NewReader(json), c[0], c[1]); err == nil {
			t.Error("accepted", c)
		}
	}
}

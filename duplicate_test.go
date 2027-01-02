package main

import "testing"

func TestKeys(t *testing.T) {
	page := func(u string) []Attempt { return []Attempt{{Kind: "page", URL: u}} }
	key := func(a []Attempt) string {
		k := keysOf(&Request{Attempts: a})
		if len(k) == 0 {
			return ""
		}
		return k[0]
	}
	same := [][2][]Attempt{
		{page("https://www.youtube.com/watch?v=abc&t=10s&list=x"), page("https://youtube.com/watch?v=abc")},
		{page("https://www.instagram.com/reel/AB/?igsh=1"), page("https://instagram.com/reel/AB")},
		{{{Kind: "direct", URL: "https://a.com/x.mp4?sig=1"}}, {{Kind: "direct", URL: "https://a.com/x.mp4?sig=2"}}},
		{{{Kind: "site", URL: "https://a.com/"}, {Kind: "direct", URL: "https://a.com/x.mp4"}}, {{Kind: "direct", URL: "https://a.com/x.mp4"}}},
	}
	for _, p := range same {
		if key(p[0]) != key(p[1]) {
			t.Errorf("%q is not %q", key(p[0]), key(p[1]))
		}
	}
	different := [][2][]Attempt{
		{page("https://www.youtube.com/watch?v=abc"), page("https://www.youtube.com/watch?v=abd")},
		{{{Kind: "stream", URL: "https://v.com/1/a.m3u8"}, page("https://x.com/p/1")[0]}, {{Kind: "stream", URL: "https://v.com/2/a.m3u8"}, page("https://x.com/p/1")[0]}},
		{{{Kind: "site", URL: "https://a.com/"}, {Kind: "direct", URL: "https://a.com/1.m3u8", Duration: 10}}, {{Kind: "site", URL: "https://a.com/"}, {Kind: "direct", URL: "https://a.com/1.m3u8", Duration: 20}}},
		{{{Kind: "image", URLs: []string{"https://a.com/i?id=1"}}}, {{Kind: "image", URLs: []string{"https://a.com/i?id=2"}}}},
	}
	for _, p := range different {
		if key(p[0]) == key(p[1]) {
			t.Errorf("both are %q", key(p[0]))
		}
	}
	if key([]Attempt{{Kind: "album", URLs: []string{"https://a.com/"}}}) != "" {
		t.Error("albums have no key")
	}
}

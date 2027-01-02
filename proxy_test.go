package main

import (
	"net/url"
	"testing"
)

func TestChooseProxy(t *testing.T) {
	for _, c := range [][4]string{
		{"https://a.com/x", "", "", ""},
		{"https://a.com/x", "p:80", "", "http://p:80"},
		{"https://a.com/x", "http=h:1;https=s:2", "", "http://s:2"},
		{"http://a.com/x", "http=h:1;https=s:2", "", "http://h:1"},
		{"https://a.com/x", "http=h:1", "", ""},
		{"https://a.com/x", "http=h:1;socks=k:3", "", "socks5://k:3"},
		{"https://in.corp.com/x", "p:80", "*.corp.com;<local>", ""},
		{"https://intranet/x", "p:80", "*.corp.com;<local>", ""},
		{"http://127.0.0.1:5/x", "p:80", "", ""},
	} {
		u, _ := url.Parse(c[0])
		got, err := chooseProxy(u, c[1], c[2])
		s := ""
		if got != nil {
			s = got.String()
		}
		if err != nil || s != c[3] {
			t.Errorf("%v: got %q %v", c, s, err)
		}
	}
}

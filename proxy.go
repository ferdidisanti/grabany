package main

// Following the proxy set in Windows, as browsers and yt-dlp do.

import (
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
)

var windowsProxy = sync.OnceValues(systemProxy)

func proxyFor(r *http.Request) (*url.URL, error) {
	if u, err := http.ProxyFromEnvironment(r); u != nil || err != nil {
		return u, err
	}
	server, bypass := windowsProxy()
	return chooseProxy(r.URL, server, bypass)
}

// chooseProxy reads Windows' settings: "host:port", or "http=host:port;https=…;socks=…".
func chooseProxy(u *url.URL, server, bypass string) (*url.URL, error) {
	host := strings.ToLower(u.Hostname())
	if server == "" || host == "localhost" || strings.HasPrefix(host, "127.") || host == "::1" {
		return nil, nil
	}
	for _, p := range strings.Split(strings.ToLower(bypass), ";") {
		p = strings.TrimSpace(p)
		if p == "<local>" && !strings.Contains(host, ".") {
			return nil, nil
		}
		if ok, _ := path.Match(p, host); ok {
			return nil, nil
		}
	}
	address := server
	if strings.Contains(server, "=") {
		address = ""
		for _, s := range strings.Split(server, ";") {
			k, v, _ := strings.Cut(strings.TrimSpace(s), "=")
			switch strings.ToLower(k) {
			case u.Scheme:
				address = v
			case "socks":
				if address == "" {
					address = "socks5://" + v
				}
			}
		}
	}
	if address == "" {
		return nil, nil
	}
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	return url.Parse(address)
}

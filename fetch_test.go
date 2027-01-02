package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSave(t *testing.T) {
	want := make([]byte, 9<<20+12345)
	rand.New(rand.NewSource(1)).Read(want)
	serve := func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "x.mp4", time.Unix(1, 0), bytes.NewReader(want))
	}
	cut := func(w http.ResponseWriter) { // closes the connection
		c, _, _ := w.(http.Hijacker).Hijack()
		c.Close()
	}
	var n atomic.Int64
	for name, c := range map[string]struct {
		handler http.HandlerFunc
		fails   bool
	}{
		"ranges": {serve, false},
		"no ranges": {func(w http.ResponseWriter, r *http.Request) {
			r.Header.Del("Range")
			serve(w, r)
		}, false},
		"only the first connection may use ranges": {func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Range") != "bytes=0-" {
				w.WriteHeader(403)
				return
			}
			serve(w, r)
		}, false},
		"later ranges ignored": {func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Range") != "bytes=0-" {
				r.Header.Del("Range")
			}
			serve(w, r)
		}, false},
		"first connection breaks": {func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Range") == "bytes=0-" {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", len(want)-1, len(want)))
				w.Header().Set("Content-Length", fmt.Sprint(len(want)))
				w.WriteHeader(206)
				w.Write(want[:300000])
				cut(w)
				return
			}
			serve(w, r)
		}, false},
		"some connections break": {func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Range") != "bytes=0-" && n.Add(1)%4 == 0 {
				cut(w)
				return
			}
			serve(w, r)
		}, false},
		"incomplete": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", fmt.Sprint(len(want)))
			w.Write(want[:500000])
			cut(w)
		}, true},
		"not found": {func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }, true},
	} {
		t.Run(strings.ReplaceAll(name, " ", "-"), func(t *testing.T) {
			s := httptest.NewServer(c.handler)
			defer s.Close()
			path := filepath.Join(t.TempDir(), "f")
			file, _ := os.Create(path)
			err := newFetcher(separate, nil, "", "").save(context.Background(), s.URL, file)
			file.Close()
			got, _ := os.ReadFile(path)
			if c.fails != (err != nil) || !c.fails && !bytes.Equal(got, want) {
				t.Errorf("err %v, %d of %d bytes, equal %v", err, len(got), len(want), bytes.Equal(got, want))
			}
		})
	}
}

func TestSaveCancelled(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "99999999")
		w.Write(make([]byte, 1000))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	file, _ := os.Create(filepath.Join(t.TempDir(), "f"))
	defer file.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := newFetcher(separate, nil, "", "").save(ctx, s.URL, file); err == nil || time.Since(start) > 3*time.Second {
		t.Error(err, time.Since(start))
	}
}

func TestPickVariant(t *testing.T) {
	list := `#EXTM3U
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="lo",NAME="a",URI="lo.m3u8"
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="hi",NAME="fr",URI="fr.m3u8"
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="hi",NAME="en",DEFAULT=YES,URI="en.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=900,RESOLUTION=640x360,CODECS="avc1.4D,mp4a.40.2",AUDIO="lo"
small.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=5000,RESOLUTION=1920x1080,CODECS="hvc1.1,mp4a.40.2",AUDIO="hi"
hevc.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=4000,RESOLUTION=1920x1080,CODECS="avc1.64,mp4a.40.2",AUDIO="hi"
/v/best.m3u8`
	for maxHeight, want := range map[float64]string{
		0: "https://h/v/best.m3u8 https://h/x/en.m3u8", 1080: "https://h/v/best.m3u8 https://h/x/en.m3u8",
		720: "https://h/x/small.m3u8 https://h/x/lo.m3u8", 144: "https://h/x/small.m3u8 https://h/x/lo.m3u8",
	} {
		if video, audio := pickVariant(list, "https://h/x/master.m3u8?t=1", maxHeight); video+" "+audio != want {
			t.Error(maxHeight, video, audio)
		}
	}
}

func TestSegments(t *testing.T) {
	key := []byte("0123456789abcdef")
	var want []byte
	var list strings.Builder
	list.WriteString("#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:7\n#EXT-X-MAP:URI=\"init\"\n#EXT-X-KEY:METHOD=AES-128,URI=\"key\"\n")
	data := map[string][]byte{"/init": []byte("INIT"), "/key": key}
	want = append(want, "INIT"...)
	for i := range 90 {
		plain := bytes.Repeat([]byte{byte(i)}, 1000+i)
		want = append(want, plain...)
		pad := 16 - len(plain)%16
		enc := append(plain, bytes.Repeat([]byte{byte(pad)}, pad)...)
		iv := make([]byte, 16)
		iv[15] = byte(7 + i)
		b, _ := aes.NewCipher(key)
		cipher.NewCBCEncrypter(b, iv).CryptBlocks(enc, enc)
		data[fmt.Sprintf("/s%d", i)] = enc
		fmt.Fprintf(&list, "#EXTINF:2.5,\ns%d\n", i)
	}
	var n atomic.Int64
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1)%9 == 0 {
			w.WriteHeader(503) // must be tried again
			return
		}
		w.Write(data[r.URL.Path])
	}))
	defer s.Close()
	if _, _, err := parseMedia(list.String(), s.URL+"/"); err == nil {
		t.Error("accepted a live stream")
	}
	f := newFetcher(transport, nil, "", "")
	join := func() error {
		segs, init, err := parseMedia(list.String()+"#EXT-X-ENDLIST", s.URL+"/")
		if err != nil || len(segs) != 90 || segs[0].seconds != 2.5 {
			t.Fatal(err, len(segs))
		}
		path := filepath.Join(t.TempDir(), "out")
		err = f.joinSegments(context.Background(), segs, init, path, make(chan struct{}, 16), new(sync.Map), func(int64, int) {})
		if got, _ := os.ReadFile(path); err == nil && !bytes.Equal(got, want) {
			t.Errorf("%d bytes, want %d", len(got), len(want))
		}
		return err
	}
	if err := join(); err != nil {
		t.Error(err)
	}
	for _, odd := range []string{"#EXT-X-KEY:METHOD=SAMPLE-AES,URI=\"k\"", "#EXT-X-BYTERANGE:5@0", "#EXT-X-DISCONTINUITY"} {
		if _, _, err := parseMedia("#EXTM3U\n"+odd+"\n#EXTINF:1,\na\n#EXT-X-ENDLIST", s.URL); err != errUnusual {
			t.Error("accepted", odd)
		}
	}
}

// Cookies must only go to the site they belong to, also after a redirect.
func TestCookiesStayHome(t *testing.T) {
	var mine, other atomic.Value
	media := append([]byte("\x00\x00\x00\x18ftypmp42"), make([]byte, 3<<20)...)
	away := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		other.Store(r.Header.Get("Cookie"))
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(media))
	}))
	defer away.Close()
	home := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mine.Store(r.Header.Get("Cookie"))
		http.Redirect(w, r, strings.Replace(away.URL, "127.0.0.1", "localhost", 1), 302)
	}))
	defer home.Close()
	for name, jar := range map[string]http.CookieJar{
		"yt-dlp": readCookies(strings.NewReader("# Netscape HTTP Cookie File\n\n127.0.0.1\tFALSE\t/\tFALSE\t0\tsid\tsecret\n#HttpOnly_.example.com\tTRUE\t/\tFALSE\t0\tother\tx\n")),
		"direct": cookieJar([]Cookie{{Domain: "127.0.0.1", HostOnly: true, Path: "/", Name: "sid", Value: "secret"}, {Domain: ".example.com", Path: "/", Name: "other", Value: "x"}}),
	} {
		file, _ := os.Create(filepath.Join(t.TempDir(), "f"))
		err := newFetcher(separate, jar, "", "").save(context.Background(), home.URL, file)
		file.Close()
		if err != nil || mine.Load() != "sid=secret" || other.Load() != "" {
			t.Errorf("%s: %v, own site got %q, other site got %q", name, err, mine.Load(), other.Load())
		}
	}
}

// Real sites use HTTPS and prefer HTTP/2, which must not get in the way.
func TestSaveOverHTTPS(t *testing.T) {
	want := make([]byte, 5<<20)
	rand.New(rand.NewSource(2)).Read(want)
	var conns atomic.Int64
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 1 {
			t.Error("used", r.Proto)
		}
		conns.Add(1)
		http.ServeContent(w, r, "x.mp4", time.Unix(1, 0), bytes.NewReader(want))
	}))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	pool := s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	tr := separate.Clone()
	tr.TLSClientConfig.RootCAs = pool
	http.Get("http://127.0.0.1:1") // the default transport being in use must not matter
	path := filepath.Join(t.TempDir(), "f")
	file, _ := os.Create(path)
	err := newFetcher(tr, nil, "", "").save(context.Background(), s.URL, file)
	file.Close()
	if got, _ := os.ReadFile(path); err != nil || !bytes.Equal(got, want) || conns.Load() < 3 {
		t.Error(err, len(got), conns.Load())
	}
}

package main

// Downloading a file over several connections at once.

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	connections  = 16
	parallelFrom = 1 << 20 // smaller files finish before more connections would help
	stallTime    = 20 * time.Second
)

// Connections stay open between downloads, which saves setting them up again.
var (
	transport = func() *http.Transport {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.MaxIdleConnsPerHost = 16
		t.Proxy = proxyFor
		return t
	}()
	// HTTP/2 would put all requests on one connection, which gains nothing on
	// sites that limit the speed of each connection.
	separate = func() *http.Transport {
		t := transport.Clone()
		t.ForceAttemptHTTP2 = false
		t.TLSClientConfig = &tls.Config{NextProtos: []string{"http/1.1"}} // or servers answer in HTTP/2 anyway
		t.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
		return t
	}()
)

type fetcher struct {
	maxHeight float64 // for streams
	header    http.Header
	client    *http.Client
	check     func(first []byte) error // looks at the start of the file; an error stops the download
	progress  func(done, total int64)  // total is 0 if unknown
}

func newFetcher(t *http.Transport, jar http.CookieJar, userAgent, referer string) *fetcher {
	h := http.Header{"Accept": {"*/*"}, "Accept-Encoding": {"identity"}}
	if userAgent != "" {
		h.Set("User-Agent", userAgent)
	}
	if referer != "" {
		h.Set("Referer", referer)
	}
	return &fetcher{header: h, client: &http.Client{Transport: t, Jar: jar}}
}

type statusError int

// refused tells whether a login could make a difference.
func (e statusError) refused() bool { return e == 401 || e == 402 || e == 403 }

func (e statusError) Error() string {
	return fmt.Sprintf("the site answered %d %s", int(e), http.StatusText(int(e)))
}

// open requests bytes from..to (to < 0: the rest). Reading fails if nothing arrives for a while.
func (f *fetcher) open(ctx context.Context, address string, from, to int64) (*http.Response, error) {
	ctx, cancel := context.WithCancel(ctx)
	r, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	r.Header = f.header.Clone()
	if to >= 0 {
		r.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to))
	} else {
		r.Header.Set("Range", fmt.Sprintf("bytes=%d-", from))
	}
	timer := time.AfterFunc(stallTime, cancel)
	resp, err := f.client.Do(r)
	if err != nil {
		timer.Stop()
		cancel()
		return nil, err
	}
	resp.Body = &stallReader{resp.Body, timer, cancel}
	if resp.StatusCode != 200 && resp.StatusCode != 206 {
		resp.Body.Close()
		return nil, statusError(resp.StatusCode)
	}
	return resp, nil
}

type stallReader struct {
	io.ReadCloser
	timer  *time.Timer
	cancel func()
}

func (s *stallReader) Read(b []byte) (int, error) {
	n, err := s.ReadCloser.Read(b)
	s.timer.Reset(stallTime)
	return n, err
}

func (s *stallReader) Close() error {
	s.timer.Stop()
	s.cancel()
	return s.ReadCloser.Close()
}

// get reads a small file whole.
func (f *fetcher) get(ctx context.Context, address string) ([]byte, string, error) {
	resp, err := f.open(ctx, address, 0, -1)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	return b, resp.Request.URL.String(), err
}

// save downloads address into file. The first connection starts at the front at
// once; if the file turns out to be large, others work from the back towards it.
// What an interrupted download left in file is used again if the site has the same file still.
func (f *fetcher) save(ctx context.Context, address string, file *os.File) error {
	resp, err := f.open(ctx, address, 0, -1)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body := bufio.NewReaderSize(resp.Body, 64<<10)
	if f.check != nil {
		first, err := body.Peek(1024)
		if err != nil && err != io.EOF {
			return err
		}
		if err := f.check(first); err != nil {
			return err
		}
	}

	total := int64(0)
	ranges := false
	if resp.StatusCode == 206 {
		if _, size, ok := strings.Cut(resp.Header.Get("Content-Range"), "/"); ok {
			fmt.Sscan(size, &total)
			ranges = strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes 0-")
		}
	} else if resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	var done atomic.Int64
	if f.progress != nil {
		stop := make(chan struct{})
		defer close(stop)
		go func() {
			for {
				select {
				case <-stop:
					return
				case <-time.After(200 * time.Millisecond):
					f.progress(done.Load(), total)
				}
			}
		}()
	}
	restart := func() error {
		done.Store(0)
		os.Remove(file.Name() + ".parts")
		_, err := file.Seek(0, io.SeekStart)
		return errors.Join(err, file.Truncate(0))
	}
	if !ranges || total < parallelFrom {
		if err := restart(); err != nil {
			return err
		}
		n, err := io.Copy(file, io.TeeReader(body, counter{&done}))
		if err == nil && total > 0 && n != total {
			err = io.ErrUnexpectedEOF
		}
		return err
	}

	size := min(max(total/(connections*2), 256<<10), 4<<20)
	count := int((total + size - 1) / size)
	p := &parts{taken: make([]bool, count), done: make([]bool, count), file: file,
		note: partsNote{Total: total, Size: size, Version: fileVersion(resp.Header)}}
	span := func(i int) (from, to int64) { return int64(i) * size, min(int64(i+1)*size, total) - 1 }
	if had := p.load(); had == 0 {
		if err := restart(); err != nil {
			return err
		}
	} else {
		for i, ok := range p.done {
			if from, to := span(i); ok {
				done.Add(to - from + 1)
			}
		}
	}
	write := func(r io.Reader, i int) error {
		from, to := span(i)
		n, err := io.Copy(io.NewOffsetWriter(file, from), io.LimitReader(io.TeeReader(r, counter{&done}), to-from+1))
		if err == nil && n != to-from+1 {
			err = io.ErrUnexpectedEOF
		}
		if err != nil {
			done.Add(-n)
			return err
		}
		p.finish(i)
		return nil
	}
	final := resp.Request.URL.String() // after redirects
	fetch := func(ctx context.Context, i int) (err error) {
		from, to := span(i)
		for try := 0; try < 4; try++ {
			if try > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(time.Duration(try) * 500 * time.Millisecond):
				}
			}
			var part *http.Response
			if part, err = f.open(ctx, final, from, to); err != nil {
				var status statusError
				if errors.As(err, &status) && status < 500 {
					return err // refused; asking again won't help
				}
				continue
			}
			if !strings.HasPrefix(part.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-%d/%d", from, to, total)) {
				part.Body.Close()
				return errors.New("the site doesn't send parts of files")
			}
			err = write(part.Body, i)
			part.Body.Close()
			if err == nil {
				return nil
			}
		}
		return err
	}
	// Each takes parts from the back until none are left. One that fails gives its part back.
	work := func() error {
		for {
			i := p.last()
			if i < 0 {
				return nil
			}
			if err := fetch(ctx, i); err != nil {
				p.release(i)
				return err
			}
		}
	}
	var wg sync.WaitGroup
	for range connections - 1 {
		wg.Add(1)
		go func() { defer wg.Done(); work() }()
	}
	for i := 0; i < len(p.taken) && p.take(i); i++ {
		if write(body, i) != nil {
			p.release(i)
			break
		}
	}
	resp.Body.Close()
	err = work()
	wg.Wait()
	if err == nil {
		err = work() // what another connection gave back at the last moment
	}
	if err == nil && !p.complete() {
		err = io.ErrUnexpectedEOF
	}
	if err == nil {
		os.Remove(file.Name() + ".parts")
		return nil
	}
	if ctx.Err() != nil {
		p.save()
		return err
	}
	// Some sites only allow one connection. Start over with just that.
	if resp, err = f.open(ctx, address, 0, -1); err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := restart(); err != nil {
		return err
	}
	n, err := io.Copy(io.NewOffsetWriter(file, 0), io.TeeReader(resp.Body, counter{&done}))
	if err == nil && n != total {
		err = io.ErrUnexpectedEOF
	}
	return err
}

type counter struct{ n *atomic.Int64 }

func (c counter) Write(b []byte) (int, error) { c.n.Add(int64(len(b))); return len(b), nil }

// parts keeps track of which pieces of a file someone is working on, and which are
// done. The latter is also written down next to the file, for if it is interrupted.
type parts struct {
	sync.Mutex
	taken, done []bool
	file        *os.File
	note        partsNote
	saving      sync.Mutex
	saved       time.Time
}

type partsNote struct {
	Total, Size int64
	Version     string // of the file on the site
	Done        []int
}

// fileVersion is "" if the site doesn't say, and then pieces from before can't be trusted.
func fileVersion(h http.Header) string {
	if h.Get("ETag") == "" && h.Get("Last-Modified") == "" {
		return ""
	}
	return h.Get("ETag") + " " + h.Get("Last-Modified")
}

// load returns how many pieces are there from before.
func (p *parts) load() int {
	b, err := os.ReadFile(p.file.Name() + ".parts")
	var old partsNote
	if err != nil || json.Unmarshal(b, &old) != nil || old.Version == "" || old.Version != p.note.Version ||
		old.Total != p.note.Total || old.Size != p.note.Size {
		return 0
	}
	n := 0
	for _, i := range old.Done {
		if i >= 0 && i < len(p.done) && !p.done[i] {
			p.done[i], p.taken[i] = true, true
			n++
		}
	}
	return n
}

func (p *parts) finish(i int) {
	p.Lock()
	p.done[i] = true
	due := time.Since(p.saved) > time.Second
	if due {
		p.saved = time.Now()
	}
	p.Unlock()
	if due {
		p.save()
	}
}

func (p *parts) save() {
	if p.note.Version == "" {
		return
	}
	p.saving.Lock()
	defer p.saving.Unlock()
	p.Lock()
	note := p.note
	for i, ok := range p.done {
		if ok {
			note.Done = append(note.Done, i)
		}
	}
	p.Unlock()
	if p.file.Sync() != nil { // first the pieces, then the note that they are there
		return
	}
	b, _ := json.Marshal(note)
	writeWhole(p.file.Name()+".parts", b)
}

func (p *parts) complete() bool {
	p.Lock()
	defer p.Unlock()
	return !slices.Contains(p.done, false)
}

func (p *parts) take(i int) bool {
	p.Lock()
	defer p.Unlock()
	if p.taken[i] {
		return false
	}
	p.taken[i] = true
	return true
}

func (p *parts) last() int {
	p.Lock()
	defer p.Unlock()
	for i := len(p.taken) - 1; i >= 0; i-- {
		if !p.taken[i] {
			p.taken[i] = true
			return i
		}
	}
	return -1
}

func (p *parts) release(i int) {
	p.Lock()
	defer p.Unlock()
	p.taken[i] = false
}

// ---------- as yt-dlp's downloader ----------

// yt-dlp fetches files over one connection, but can hand them to curl. Started
// under the name "curl", this program takes the options yt-dlp gives curl.
func runAsCurl(args []string) int {
	if len(args) == 1 && args[0] == "-V" {
		fmt.Println("curl 8.0.0 (GrabAny)")
		return 0
	}
	out, address := "", ""
	header := http.Header{}
	var jar http.CookieJar
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-o", "--header", "--cookie", "--continue-at", "--retry", "--limit-rate", "--max-filesize", "--interface", "--proxy":
			i++
			if i == len(args) {
				return 2
			}
			switch args[i-1] {
			case "-o":
				out = args[i]
			case "--header":
				k, v, _ := strings.Cut(args[i], ":")
				header.Set(strings.TrimSpace(k), strings.TrimSpace(v))
			case "--cookie":
				jar = readCookies(os.Stdin)
			case "--proxy":
				if proxy, err := url.Parse(args[i]); err == nil && args[i] != "" {
					separate.Proxy = http.ProxyURL(proxy)
				}
			}
		case "--":
			if i+1 < len(args) {
				address = args[i+1]
			}
			i = len(args)
		}
	}
	if out == "" || address == "" {
		return 2
	}
	// Under another name until it is complete: yt-dlp would take it for the beginning of the file.
	file, err := os.OpenFile(out+".grab", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 23
	}
	f := newFetcher(separate, jar, "", "")
	header.Set("Accept-Encoding", "identity")
	f.header = header
	speed := speedometer()
	f.progress = func(done, total int64) {
		if total > 0 {
			rate, left := speed(done, total)
			fmt.Printf("CG-PROGRESS|%.1f%%|%s|%s\n", float64(done)*100/float64(total), rate, left)
		}
	}
	err = f.save(context.Background(), address, file)
	if cerr := file.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(out+".grab", out)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 22
	}
	return 0
}

// readCookies reads the format yt-dlp writes (see writeCookies).
func readCookies(r io.Reader) http.CookieJar {
	jar, _ := cookiejar.New(nil)
	for sc := bufio.NewScanner(r); sc.Scan(); {
		line := strings.TrimPrefix(sc.Text(), "#HttpOnly_")
		c := strings.Split(line, "\t")
		if len(c) != 7 || strings.HasPrefix(line, "#") {
			continue
		}
		host := strings.TrimPrefix(c[0], ".")
		hc := &http.Cookie{Name: c[5], Value: c[6], Path: c[2], Secure: c[3] == "TRUE"}
		if c[1] == "TRUE" {
			hc.Domain = host
		}
		jar.SetCookies(&url.URL{Scheme: "https", Host: host, Path: "/"}, []*http.Cookie{hc})
	}
	return jar
}

// speedometer describes the speed and the time left, as yt-dlp does.
func speedometer() func(done, total int64) (rate, left string) {
	start, first, last := time.Now(), int64(-1), int64(0)
	return func(done, total int64) (string, string) {
		if done <= 0 {
			return "Unknown", "Unknown"
		}
		if first < 0 || done < last { // some of it may be from before
			start, first = time.Now(), done
		}
		last = done
		if done == first {
			return "Unknown", "Unknown"
		}
		perSecond := float64(done-first) / max(time.Since(start).Seconds(), 0.001)
		s := int(float64(total-done) / perSecond)
		return fmt.Sprintf("%.1f MB/s", perSecond/1e6), fmt.Sprintf("%02d:%02d", s/60, s%60)
	}
}

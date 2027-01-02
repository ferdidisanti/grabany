package main

// Downloading a finished HLS stream (.m3u8), the kind most players use.
// Anything unusual is refused, and left to yt-dlp.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const segmentsAtOnce = 24

var errUnusual = errors.New("not a stream GrabAny can join itself")

var hlsAttr = regexp.MustCompile(`([A-Z0-9-]+)=("[^"]*"|[^,]*)`)

func attrs(line string) map[string]string {
	_, list, _ := strings.Cut(line, ":")
	out := map[string]string{}
	for _, m := range hlsAttr.FindAllStringSubmatch(list, -1) {
		out[m[1]] = strings.Trim(m[2], `"`)
	}
	return out
}

func join(base, ref string) string {
	b, err := url.Parse(base)
	if err != nil {
		return ref
	}
	u, err := b.Parse(ref)
	if err != nil {
		return ref
	}
	return u.String()
}

// pickVariant chooses the best picture (within maxHeight, if set) from a master playlist, and the sound
// that goes with it ("" if it is in the same stream).
func pickVariant(list, base string, maxHeight float64) (video, audio string) {
	type rank [4]float64 // height, frame rate, H.264, bits per second
	var best rank
	group, lines := "", strings.Split(list, "\n")
	for i, line := range lines {
		if !strings.HasPrefix(line, "#EXT-X-STREAM-INF:") {
			continue
		}
		a := attrs(line)
		next := ""
		for _, l := range lines[i+1:] {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
				next = l
				break
			}
		}
		var r rank
		w, h, _ := strings.Cut(a["RESOLUTION"], "x")
		r[0], _ = strconv.ParseFloat(h, 64)
		if width, _ := strconv.ParseFloat(w, 64); width > 0 && width < r[0] {
			r[0] = width // a 1080p video held upright is 1080 wide
		}
		if maxHeight > 0 && r[0] > maxHeight {
			r[0] = -r[0] // only if there is nothing smaller, and then the smallest
		}
		r[1], _ = strconv.ParseFloat(a["FRAME-RATE"], 64)
		if strings.Contains(a["CODECS"], "avc") {
			r[2] = 1
		}
		r[3], _ = strconv.ParseFloat(a["BANDWIDTH"], 64)
		better := video == ""
		for k := range r {
			if r[k] != best[k] {
				better = better || r[k] > best[k]
				break
			}
		}
		if next != "" && better {
			best, video, group = r, join(base, next), a["AUDIO"]
		}
	}
	for _, line := range lines {
		if a := attrs(line); group != "" && strings.HasPrefix(line, "#EXT-X-MEDIA:") && a["TYPE"] == "AUDIO" && a["GROUP-ID"] == group &&
			a["URI"] != "" && (audio == "" || a["DEFAULT"] == "YES") {
			audio = join(base, a["URI"])
		}
	}
	return video, audio
}

type segment struct {
	url     string
	key     string // address of the AES-128 key, if encrypted
	iv      []byte
	seconds float64
}

// parseMedia reads the list of a stream's parts.
func parseMedia(list, base string) (segs []segment, init string, err error) {
	if !strings.Contains(list, "#EXT-X-ENDLIST") {
		return nil, "", errors.New("this stream is still live")
	}
	seq, seconds := uint64(0), 0.0
	key, iv := "", []byte(nil)
	for _, line := range strings.Split(list, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case strings.HasPrefix(line, "#EXT-X-MEDIA-SEQUENCE:"):
			seq, _ = strconv.ParseUint(line[22:], 10, 64)
		case strings.HasPrefix(line, "#EXTINF:"):
			d, _, _ := strings.Cut(line[8:], ",")
			seconds, _ = strconv.ParseFloat(d, 64)
		case strings.HasPrefix(line, "#EXT-X-BYTERANGE"), line == "#EXT-X-DISCONTINUITY":
			return nil, "", errUnusual
		case strings.HasPrefix(line, "#EXT-X-MAP:"):
			a := attrs(line)
			if a["BYTERANGE"] != "" || a["URI"] == "" || len(segs) > 0 || key != "" {
				return nil, "", errUnusual
			}
			init = join(base, a["URI"])
		case strings.HasPrefix(line, "#EXT-X-KEY:"):
			a := attrs(line)
			key, iv = "", nil
			if a["METHOD"] == "NONE" {
				break
			}
			if a["METHOD"] != "AES-128" || a["KEYFORMAT"] != "" && a["KEYFORMAT"] != "identity" {
				return nil, "", errUnusual
			}
			key = join(base, a["URI"])
			if a["IV"] != "" {
				if iv, err = hex.DecodeString(strings.TrimPrefix(strings.ToLower(a["IV"]), "0x")); err != nil || len(iv) != 16 {
					return nil, "", errUnusual
				}
			}
		case !strings.HasPrefix(line, "#"):
			s := segment{url: join(base, line), key: key, iv: iv, seconds: seconds}
			if key != "" && iv == nil {
				s.iv = make([]byte, 16)
				binary.BigEndian.PutUint64(s.iv[8:], seq)
			}
			segs = append(segs, s)
			seq++
		}
	}
	if len(segs) == 0 {
		return nil, "", errUnusual
	}
	return segs, init, nil
}

func decrypt(data, key, iv []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil || len(data) == 0 || len(data)%16 != 0 {
		return nil, errUnusual
	}
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(data, data)
	pad := int(data[len(data)-1])
	if pad == 0 || pad > 16 {
		return nil, errUnusual
	}
	return data[:len(data)-pad], nil
}

// saveStream downloads the stream at address into an MP4 in dir. If duration is
// known, a stream of another length is refused.
func (f *fetcher) saveStream(ctx context.Context, address string, duration float64, dir string) (string, error) {
	get := func(address string) (string, string, error) {
		b, final, err := f.get(ctx, address)
		if err == nil && !bytes.HasPrefix(bytes.TrimPrefix(b, []byte("\uFEFF")), []byte("#EXTM3U")) {
			err = errUnusual
		}
		return strings.ReplaceAll(string(b), "\r", ""), final, err
	}
	list, base, err := get(address)
	if err != nil {
		return "", err
	}
	type track struct {
		segs []segment
		init string
		file string
		err  error
	}
	tracks := []*track{{file: filepath.Join(dir, "picture")}}
	if strings.Contains(list, "#EXT-X-STREAM-INF:") {
		video, audio := pickVariant(list, base, f.maxHeight)
		if video == "" {
			return "", errUnusual
		}
		addresses := []string{video}
		if audio != "" && audio != video {
			addresses = append(addresses, audio)
			tracks = append(tracks, &track{file: filepath.Join(dir, "sound")})
		}
		var wg sync.WaitGroup
		for i, t := range tracks {
			wg.Add(1)
			go func() {
				defer wg.Done()
				var list, base string
				if list, base, t.err = get(addresses[i]); t.err == nil {
					t.segs, t.init, t.err = parseMedia(list, base)
				}
			}()
		}
		wg.Wait()
	} else {
		tracks[0].segs, tracks[0].init, tracks[0].err = parseMedia(list, base)
	}
	count, seconds := 0, 0.0
	for i, t := range tracks {
		if t.err != nil {
			return "", t.err
		}
		count += len(t.segs)
		for _, s := range t.segs {
			if i == 0 {
				seconds += s.seconds
			}
		}
	}
	if margin := 2 + duration*0.02; duration > 0 && (seconds < duration-margin || seconds > duration+margin) {
		return "", errors.New("the stream is another video")
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var bytesDone, segsDone atomic.Int64
	if f.progress != nil {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-time.After(200 * time.Millisecond):
					if n := segsDone.Load(); n > 0 {
						b := bytesDone.Load()
						f.progress(b, b*int64(count)/n)
					}
				}
			}
		}()
	}
	slots := make(chan struct{}, segmentsAtOnce)
	var keys sync.Map
	var wg sync.WaitGroup
	for _, t := range tracks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if t.err = f.joinSegments(ctx, t.segs, t.init, t.file, slots, &keys, func(bytes int64, segs int) {
				bytesDone.Add(bytes)
				segsDone.Add(int64(segs))
			}); t.err != nil {
				cancel()
			}
		}()
	}
	wg.Wait()
	args := []string{"-nostdin", "-loglevel", "error", "-y"}
	var failed error
	for _, t := range tracks {
		if t.err != nil && (failed == nil || errors.Is(failed, context.Canceled)) {
			failed = t.err
		}
		args = append(args, "-i", t.file)
	}
	if failed != nil {
		return "", failed
	}
	if len(tracks) == 2 {
		args = append(args, "-map", "0:v:0", "-map", "1:a:0")
	}
	out := filepath.Join(dir, "video.mp4")
	cmd := exec.CommandContext(ctx, toolPath("ffmpeg"), append(args, "-c", "copy", out)...)
	hideWindow(cmd)
	if msg, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("joining the stream: %w: %.200s", err, msg)
	}
	return out, nil
}

// joinSegments fetches parts at the same time and writes them in order, going on
// after the ones an interrupted download left.
func (f *fetcher) joinSegments(ctx context.Context, segs []segment, init, path string, slots chan struct{}, keys *sync.Map, got func(bytes int64, segs int)) (err error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	out := bufio.NewWriterSize(file, 1<<20)
	type result struct {
		data []byte
		err  error
	}
	if init != "" {
		segs = append([]segment{{url: init}}, segs...)
	}
	// What is there, and which stream it is from.
	type segsNote struct {
		Stream string
		Segs   int
		Bytes  int64
	}
	note := segsNote{Stream: streamID(segs)}
	var old segsNote
	if b, err := os.ReadFile(path + ".parts"); err == nil && json.Unmarshal(b, &old) == nil && old.Stream == note.Stream && old.Segs <= len(segs) {
		if st, err := file.Stat(); err == nil && st.Size() >= old.Bytes {
			note = old
		}
	}
	if err := file.Truncate(note.Bytes); err != nil {
		return err
	}
	if _, err := file.Seek(note.Bytes, io.SeekStart); err != nil {
		return err
	}
	if note.Segs > 0 {
		got(note.Bytes, note.Segs)
		segs = segs[note.Segs:]
	}
	saved := time.Now()
	save := func() error {
		saved = time.Now()
		if err := errors.Join(out.Flush(), file.Sync()); err != nil {
			return err
		}
		b, _ := json.Marshal(note)
		return writeWhole(path+".parts", b)
	}
	defer func() {
		if err != nil {
			save()
		}
	}()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan chan result, segmentsAtOnce*2) // limits how much waits in memory
	go func() {
		defer close(results)
		for _, s := range segs {
			r := make(chan result, 1)
			select {
			case results <- r:
			case <-ctx.Done():
				return
			}
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				r <- result{err: ctx.Err()}
				return
			}
			go func() {
				defer func() { <-slots }()
				data, err := f.segment(ctx, s, keys)
				r <- result{data, err}
			}()
		}
	}()
	n := 0
	for r := range results {
		x := <-r
		if x.err != nil {
			return x.err
		}
		if _, err := out.Write(x.data); err != nil {
			return err
		}
		got(int64(len(x.data)), 1)
		n++
		note.Segs++
		note.Bytes += int64(len(x.data))
		if time.Since(saved) > time.Second {
			if err := save(); err != nil {
				return err
			}
		}
	}
	if n != len(segs) {
		return ctx.Err()
	}
	return save()
}

// streamID tells streams apart. The server and signature in the addresses may change.
func streamID(segs []segment) string {
	h := sha256.New()
	for _, s := range segs {
		p := s.url
		if u, err := url.Parse(p); err == nil {
			p = u.Path
		}
		fmt.Fprintf(h, "%s %.3f %x\n", p, s.seconds, s.iv)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (f *fetcher) segment(ctx context.Context, s segment, keys *sync.Map) ([]byte, error) {
	data, err := f.insist(ctx, s.url)
	if err != nil || s.key == "" {
		return data, err
	}
	key, ok := keys.Load(s.key)
	if !ok {
		b, err := f.insist(ctx, s.key)
		if err != nil {
			return nil, err
		}
		key, _ = keys.LoadOrStore(s.key, b)
	}
	return decrypt(data, key.([]byte), s.iv)
}

func (f *fetcher) insist(ctx context.Context, address string) (data []byte, err error) {
	for try := 0; try < 4; try++ {
		if try > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(try) * 500 * time.Millisecond):
			}
		}
		if data, err = f.whole(ctx, address); err == nil {
			return data, nil
		}
	}
	return nil, err
}

// whole reads one part and makes sure none of it is missing.
func (f *fetcher) whole(ctx context.Context, address string) ([]byte, error) {
	resp, err := f.open(ctx, address, 0, -1)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body) // fails if the connection ends early
}

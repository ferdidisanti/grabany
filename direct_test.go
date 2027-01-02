package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceWith(t *testing.T) {
	dir := t.TempDir()
	put := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	files := func() (out []string) {
		l, _ := os.ReadDir(dir)
		for _, f := range l {
			b, _ := os.ReadFile(filepath.Join(dir, f.Name()))
			out = append(out, f.Name()+"="+string(b))
			os.Remove(filepath.Join(dir, f.Name()))
		}
		return out
	}
	check := func(name, got, want string, left ...string) {
		t.Helper()
		f := files()
		if filepath.Base(got) != want || len(f) != len(left) {
			t.Errorf("%s: got %s, files %v", name, got, f)
			return
		}
		for i := range f {
			if f[i] != left[i] {
				t.Errorf("%s: files %v", name, f)
			}
		}
	}

	s := remember(put("a.jpg", "small"))
	check("nothing better", s.replaceWith(s.path), "a.jpg", "a.jpg=small")
	s = remember(put("a.jpg", "small"))
	check("better", s.replaceWith(put("b.png", "large")), "b.png", "b.png=large")
	s = remember(put("a.jpg", "small"))
	check("better, same name", s.replaceWith(put("a (2).jpg", "large")), "a.jpg", "a.jpg=large")
	s = remember(put("a.jpg", "same"))
	check("identical", s.replaceWith(put("b.jpg", "same")), "a.jpg", "a.jpg=same")
	s = remember(put("a.jpg", "small"))
	put("a.jpg", "edited by you")
	check("changed meanwhile", s.replaceWith(put("b.png", "large")), "b.png", "a.jpg=edited by you", "b.png=large")
	s = remember(put("a.jpg", "small"))
	os.Remove(s.path)
	check("moved meanwhile", s.replaceWith(put("b.png", "large")), "b.png", "b.png=large")
}

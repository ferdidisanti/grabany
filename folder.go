package main

import (
	"errors"
	"os"
	"path/filepath"
)

// saveDir is the folder chosen for this download, Downloads if none was.
func saveDir(req *Request) string {
	if req.Dir == "" {
		return downloadsDir()
	}
	return filepath.Clean(req.Dir)
}

func checkDir(req *Request) error {
	if req.Dir == "" {
		return nil
	}
	if st, err := os.Stat(req.Dir); !filepath.IsAbs(req.Dir) || err != nil || !st.IsDir() {
		return errors.New("The folder " + req.Dir + " can't be found. Choose another one with the GrabAny icon in the browser toolbar.")
	}
	return nil
}

// dirName is what to call the folder in messages.
func dirName(req *Request) string {
	if req.Dir == "" {
		return "Downloads"
	}
	dir := filepath.Clean(req.Dir)
	if filepath.Dir(dir) == dir {
		return dir // a whole drive
	}
	return filepath.Base(dir)
}

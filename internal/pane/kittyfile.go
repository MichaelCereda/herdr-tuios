package pane

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"tuios.dev/vt"
)

const (
	maxPicture = 64 << 20  // a picture's bytes in a file
	maxUpload  = 96 << 20  // an upload in parts, as base64
	maxWaiting = 192 << 20 // all that waits to go out
)

// readPicture returns what is in the file a program names for a picture, at
// most limit bytes, or nil: only a regular file named in full is read. A
// temporary one (t=t) is the terminal's to delete once read. It has to lie in
// a temporary folder and carry the protocol's name. Links are followed first,
// and everything after that is about the file they lead to.
func readPicture(medium vt.KittyGraphicsMedium, path string, limit int) []byte {
	temporary := medium == vt.KittyMediumTempFile
	if !temporary && medium != vt.KittyMediumFile || !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return nil
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil || vt.KittySensitivePath(path) {
		return nil
	}
	if temporary && !(strings.Contains(filepath.Base(path), vt.KittyTempMarker) && vt.KittyInTempDir(path)) {
		return nil
	}
	// Without O_NONBLOCK a pipe would wait for its other end.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(b) == 0 || len(b) > limit {
		return nil
	}
	if temporary {
		if now, err := os.Lstat(path); err == nil && os.SameFile(now, info) {
			_ = os.Remove(path)
		}
	}
	return b
}

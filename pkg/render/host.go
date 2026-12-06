package render

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"sync"
)

const stagingSuffix = ".galley-partial"

// DirHost is a Host that writes into a destination directory and reads assets
// from an asset directory. Both are opened with os.Root, so no name, link or
// ".." reaches outside them (INV-3, INV-4). Output is staged: it becomes
// visible at Commit, and Abort removes it (INV-7).
type DirHost struct {
	out    *os.Root
	assets *os.Root // nil: no assets

	mu    sync.Mutex
	files []*stagedFile
	diags []Diagnostic
}

type stagedFile struct {
	name string // final name
	f    *os.File
}

// NewDirHost opens the destination directory, which must exist, and the
// asset directory, "" for none.
func NewDirHost(dest, assets string) (*DirHost, error) {
	out, err := os.OpenRoot(dest)
	if err != nil {
		return nil, fmt.Errorf("render: destination: %w", err)
	}
	h := &DirHost{out: out}
	if assets != "" {
		if h.assets, err = os.OpenRoot(assets); err != nil {
			_ = out.Close()
			return nil, fmt.Errorf("render: assets: %w", err)
		}
	}
	return h, nil
}

// validName reports whether name is a clean relative path inside a directory.
func validName(name string) bool {
	return fs.ValidPath(name) && name != "." && path.Clean(name) == name
}

// Asset implements Host.
func (h *DirHost) Asset(_ context.Context, ref string) (io.ReadCloser, error) {
	if h.assets == nil {
		return nil, errors.New("render: this conversion has no asset directory")
	}
	if !validName(ref) {
		return nil, fmt.Errorf("render: asset %q is not a relative path inside the asset directory", ref)
	}
	f, err := h.assets.Open(ref)
	if err != nil {
		return nil, fmt.Errorf("render: asset %q: %w", ref, err)
	}
	return f, nil
}

// Create implements Host.
func (h *DirHost) Create(_ context.Context, name string) (io.WriteCloser, error) {
	if !validName(name) {
		return nil, fmt.Errorf("render: output %q is not a relative path inside the destination", name)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if slices.ContainsFunc(h.files, func(s *stagedFile) bool { return s.name == name }) {
		return nil, fmt.Errorf("render: output %q is created twice", name)
	}
	if dir := path.Dir(name); dir != "." {
		if err := h.out.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("render: output %q: %w", name, err)
		}
	}
	f, err := h.out.OpenFile(name+stagingSuffix, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, fmt.Errorf("render: output %q: %w", name, err)
	}
	h.files = append(h.files, &stagedFile{name: name, f: f})
	return f, nil
}

// Report implements Host.
func (h *DirHost) Report(d Diagnostic) {
	h.mu.Lock()
	h.diags = append(h.diags, d)
	h.mu.Unlock()
}

// Diagnostics returns a copy of the diagnostics reported so far.
func (h *DirHost) Diagnostics() []Diagnostic {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.diags)
}

// Commit makes the staged files visible, under their names.
func (h *DirHost) Commit() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	var first error
	for _, s := range h.files {
		if err := s.f.Close(); err != nil && !errors.Is(err, os.ErrClosed) && first == nil {
			first = fmt.Errorf("render: output %q: %w", s.name, err)
		}
	}
	if first != nil {
		h.abortLocked()
		return first
	}
	for i, s := range h.files {
		if err := h.out.Rename(s.name+stagingSuffix, s.name); err != nil {
			h.files = h.files[i:]
			h.abortLocked()
			return fmt.Errorf("render: output %q: %w", s.name, err)
		}
	}
	h.files = nil
	return nil
}

// Abort removes the staged files. It is safe to call at any time, and again.
func (h *DirHost) Abort() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.abortLocked()
}

func (h *DirHost) abortLocked() {
	for _, s := range h.files {
		_ = s.f.Close()
		_ = h.out.Remove(s.name + stagingSuffix)
	}
	h.files = nil
}

// Close releases the directories. Call it after Commit or Abort.
func (h *DirHost) Close() error {
	h.Abort()
	err := h.out.Close()
	if h.assets != nil {
		if e := h.assets.Close(); err == nil {
			err = e
		}
	}
	return err
}

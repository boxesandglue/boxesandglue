package render

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func newHost(t *testing.T) (*DirHost, string, string) {
	t.Helper()
	dest, assets := t.TempDir(), t.TempDir()
	h, err := NewDirHost(dest, assets)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Abort() })
	return h, dest, assets
}

func TestCreateWritesNothingVisibleUntilCommit(t *testing.T) {
	h, dest, _ := newHost(t)
	w, err := h.Create(context.Background(), "sub/out.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, "hello"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "sub", "out.txt")); err == nil {
		t.Error("the file is visible before Commit")
	}
	if err := h.Commit(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dest, "sub", "out.txt"))
	if err != nil || string(b) != "hello" {
		t.Errorf("after Commit: %q, %v", b, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dest, "sub", "*partial*")); len(left) != 0 {
		t.Errorf("staging files left: %v", left)
	}
}

func TestAbortLeavesNoFile(t *testing.T) {
	h, dest, _ := newHost(t)
	w, _ := h.Create(context.Background(), "out.txt")
	_, _ = io.WriteString(w, "half")
	h.Abort()
	if ents, _ := os.ReadDir(dest); len(ents) != 0 {
		t.Errorf("Abort left %d entries in the destination", len(ents))
	}
}

// INV-4: no output file is created outside the destination.
func TestCreateRefusesNamesOutsideTheDestination(t *testing.T) {
	h, dest, _ := newHost(t)
	outside := filepath.Join(filepath.Dir(dest), "escaped.txt")
	for _, name := range []string{"", ".", "..", "../escaped.txt", "a/../../escaped.txt", "/etc/passwd", outside, "a//b", "a/./b"} {
		if w, err := h.Create(context.Background(), name); err == nil {
			w.Close()
			t.Errorf("Create(%q) was accepted", name)
		}
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("a file was written outside the destination")
	}
}

func TestCreateRefusesASymlinkOutTheDestination(t *testing.T) {
	h, dest, _ := newHost(t)
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(dest, "link")); err != nil {
		t.Skip("no symlinks:", err)
	}
	if w, err := h.Create(context.Background(), "link/out.txt"); err == nil {
		w.Close()
		t.Error("Create followed a symlink out of the destination")
	}
}

func TestCreateRefusesTheSameNameTwice(t *testing.T) {
	h, _, _ := newHost(t)
	if _, err := h.Create(context.Background(), "a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(context.Background(), "a.txt"); err == nil {
		t.Error("a second Create of the same name was accepted")
	}
}

func TestAssetReadsOnlyUnderTheAssetDirectory(t *testing.T) {
	h, _, assets := newHost(t)
	if err := os.WriteFile(filepath.Join(assets, "logo.svg"), []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(filepath.Dir(assets), "secret.txt")
	if err := os.WriteFile(secret, []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(secret) })
	r, err := h.Asset(context.Background(), "logo.svg")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	r.Close()
	if string(b) != "<svg/>" {
		t.Errorf("asset = %q", b)
	}
	for _, ref := range []string{"../secret.txt", "/etc/passwd", secret, "", "nope.svg"} {
		if r, err := h.Asset(context.Background(), ref); err == nil {
			r.Close()
			t.Errorf("Asset(%q) was accepted", ref)
		}
	}
}

func TestAssetWithoutADirectoryIsRefused(t *testing.T) {
	h, err := NewDirHost(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Asset(context.Background(), "a.png"); err == nil {
		t.Error("Asset worked with no asset directory")
	}
}

func TestReportCollectsDiagnostics(t *testing.T) {
	h, _, _ := newHost(t)
	h.Report(Diagnostic{Severity: SeverityWarning, Code: "x", Message: "m"})
	got := h.Diagnostics()
	if len(got) != 1 || got[0].Code != "x" {
		t.Errorf("Diagnostics = %+v", got)
	}
	got[0].Code = "changed"
	if h.Diagnostics()[0].Code != "x" {
		t.Error("Diagnostics returns the internal slice")
	}
}

func TestNewDirHostRefusesMissingDirectories(t *testing.T) {
	if _, err := NewDirHost(filepath.Join(t.TempDir(), "nope"), ""); err == nil {
		t.Error("a missing destination was accepted")
	}
	if _, err := NewDirHost(t.TempDir(), filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("a missing asset directory was accepted")
	}
}

func TestCloseReleasesTheDirectories(t *testing.T) {
	h, dest, _ := newHost(t)
	if _, err := h.Create(context.Background(), "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(dest); len(ents) != 0 {
		t.Errorf("Close left %d entries", len(ents))
	}
}

func TestCommitFailsWhenAStagedFileIsGone(t *testing.T) {
	h, dest, _ := newHost(t)
	if _, err := h.Create(context.Background(), "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dest, "a.txt"+stagingSuffix)); err != nil {
		t.Fatal(err)
	}
	if err := h.Commit(); err == nil {
		t.Error("Commit succeeded with its staged file removed")
	}
}

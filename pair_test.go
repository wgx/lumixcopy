package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lumixcopy/internal/camera"
)

func TestPairWithExistingRAW(t *testing.T) {
	dir := t.TempDir()
	raw := camera.Original{Name: "P1030432.RW2", Size: 3}
	jpg := camera.Original{Name: "P1030432.JPG", Size: 3}
	pair := []camera.Original{raw, jpg}
	path := filepath.Join(dir, raw.Path())
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("raw"), 0600); err != nil {
		t.Fatal(err)
	}
	f := new(fake)
	for i := 0; i < 2; i++ {
		code := copyFiles(context.Background(), f, selectFiles(pair, false, false), dir, false, 0, time.Now())
		if code != 0 || f.calls != 1 {
			t.Fatal(code, f.calls)
		}
	}
	for name, want := range map[string]string{path: "raw", filepath.Join(dir, jpg.Path()): "abc"} {
		if b, err := os.ReadFile(name); err != nil || string(b) != want {
			t.Fatal(name, err)
		}
	}
}

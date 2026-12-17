package main

import (
	"context"
	"lumixcopy/internal/camera"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

type fake struct {
	calls int
	err   error
}

func (f *fake) Download(ctx context.Context, o camera.Original, r *os.Root, report camera.Progress) (int64, error) {
	f.calls++
	if f.err != nil {
		return 0, f.err
	}
	if err := r.MkdirAll(filepath.Dir(o.Path()), 0755); err != nil {
		return 0, err
	}
	return 3, r.WriteFile(o.Path(), []byte("abc"), 0600)
}
func TestIncremental(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "photos")
	a := camera.Original{Name: "P1030393.RW2", Size: 3}
	b := camera.Original{Name: "P1030393.JPG", Size: 3}
	both := []camera.Original{a, b}
	f := new(fake)
	check := func(files []camera.Original, dry bool, code, calls int) {
		t.Helper()
		got := copyFiles(context.Background(), f, files, dir, dry, 0, time.Now())
		if got != code || f.calls != calls {
			t.Fatalf("exit %d downloads %d", got, f.calls)
		}
	}
	check(both, true, 0, 0)
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatal("dry run wrote directory")
	}
	check(selectFiles(both, true, false), false, 0, 1)
	check(selectFiles(both, false, true), false, 0, 2)
	check(both, false, 0, 2)
	check([]camera.Original{a, a}, false, 5, 2)
	a.Size = 4
	check([]camera.Original{a}, false, 5, 2)
	a.Size = 0
	check([]camera.Original{a}, false, 5, 2)
	if data, e := os.ReadFile(filepath.Join(dir, a.Path())); e != nil || string(data) != "abc" {
		t.Fatal("changed existing file")
	}
	a.Name = "P1030421.RW2"
	f.err = syscall.Errno(112)
	check([]camera.Original{a}, false, 4, 3)
}

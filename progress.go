package main

import (
	"fmt"
	"io"
	"lumixcopy/internal/camera"
	"os"
	"time"
)

// Track only successfully published files across attempts. When a listing
// omits sizes, give each file equal weight and count the current fraction.
type progress struct {
	out         io.Writer
	label       string
	total, done int64
	byFile      bool
	last        time.Time
}

func newProgress(out *os.File, files []camera.Original, planned int64) *progress {
	p := &progress{total: planned}
	if info, err := out.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
		p.out = out
	}
	for _, f := range files {
		if f.Size <= 0 {
			p.byFile = true
			p.total = int64(len(files))
			break
		}
	}
	return p
}
func (p *progress) callback() camera.Progress {
	if p.out == nil {
		return nil
	}
	return func(n, size int64) { p.update(n, size, time.Now()) }
}
func (p *progress) update(n, size int64, now time.Time) {
	if size == 0 {
		fmt.Fprintf(p.out, "\r%*s\r", len(p.line(0, 0)), "")
		p.last = time.Time{}
		return
	}
	if !p.last.IsZero() && now.Sub(p.last) < 100*time.Millisecond {
		return
	}
	p.last = now
	// Reserve 100% for data that has passed validation and publication.
	file := min(99, n*100/size)
	overall := (p.done + n) * 100 / p.total
	if p.byFile {
		overall = (p.done*100 + file) / p.total
	}
	fmt.Fprintf(p.out, "\r%s", p.line(file, min(99, overall)))
}
func (p *progress) line(file, overall int64) string {
	return fmt.Sprintf("%s  File %3d%%  Overall %3d%%", p.label, file, overall)
}
func (p *progress) complete(n int64) string {
	if p.byFile {
		p.done++
	} else {
		p.done += n
	}
	return p.line(100, p.done*100/p.total)
}

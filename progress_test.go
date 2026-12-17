package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"lumixcopy/internal/camera"
)

func TestProgressRetryAndCompletion(t *testing.T) {
	var buf bytes.Buffer
	p := progress{out: &buf, total: 400, label: "[2/2] photo.RW2"}
	if !strings.HasSuffix(p.complete(100), "Overall  25%") {
		t.Fatal("incorrect byte weighting")
	}
	start := time.Now()
	p.update(150, 300, start)
	if got := buf.String(); got != "\r[2/2] photo.RW2  File  50%  Overall  62%" {
		t.Fatal(got)
	}
	buf.Reset()
	p.update(200, 300, start.Add(50*time.Millisecond))
	if buf.Len() != 0 {
		t.Fatal("unthrottled output")
	}
	p.update(0, 0, start)
	buf.Reset()
	p.update(0, 300, start)
	if !strings.HasSuffix(buf.String(), "File   0%  Overall  25%") {
		t.Fatal("retry", buf.String())
	}
	p.update(300, 300, start.Add(time.Second))
	if !strings.HasSuffix(buf.String(), "File  99%  Overall  99%") {
		t.Fatal("unverified completion", buf.String())
	}
	if !strings.HasSuffix(p.complete(300), "File 100%  Overall 100%") {
		t.Fatal("completion")
	}
}

func TestProgressUnknownAndRedirected(t *testing.T) {
	log, e := os.CreateTemp(t.TempDir(), "log")
	if e != nil {
		t.Fatal(e)
	}
	defer log.Close()
	p := newProgress(log, []camera.Original{{Size: 10}, {Size: 0}}, 10)
	if p.callback() != nil {
		t.Fatal("redirected updates")
	}
	var b bytes.Buffer
	p.out = &b
	p.complete(10)
	p.callback()(100, 200)
	if !strings.HasSuffix(b.String(), "File  50%  Overall  75%") {
		t.Fatal(b.String())
	}
}

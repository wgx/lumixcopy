package main

import (
	"context"
	"lumixcopy/internal/camera"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSelectedLive(t *testing.T) {
	ip := os.Getenv("LUMIX_LIVE_IP")
	names := os.Getenv("LUMIX_LIVE_NAMES")
	dest := os.Getenv("LUMIX_LIVE_DIRECTORY")
	if ip == "" || names == "" || dest == "" {
		t.Skip("requires explicit live settings")
	}
	ctx := context.Background()
	d, e := camera.Find(ctx, ip)
	if e != nil {
		t.Fatal(e)
	}
	c, _, e := camera.Inspect(ctx, d)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	if e = c.Pair(ctx); e != nil {
		t.Fatal(e)
	}
	for run := 0; run < 2; run++ {
		files, issues, e := c.List(ctx, false)
		if e != nil || len(issues) != 0 {
			t.Fatal(e, issues)
		}
		var selected []camera.Original
		for _, o := range files {
			if strings.Contains(","+names+",", ","+o.Name+",") {
				selected = append(selected, o)
			}
		}
		if len(selected) != len(strings.Split(names, ",")) {
			t.Fatal("cannot match all requested test originals")
		}
		if run == 1 {
			for _, o := range selected {
				fi, err := os.Stat(dest + string(os.PathSeparator) + o.Path())
				if err != nil || fi.Size() != o.Size {
					t.Fatal(o.Name, err)
				}
			}
		}
		if code := copyFiles(ctx, c, selected, dest, false, 0, time.Now()); code != 0 {
			t.Fatal(code)
		}
	}
}

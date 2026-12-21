package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"lumixcopy/internal/camera"
	"os"
	"os/signal"
	"strings"
	"time"
)

func main() { os.Exit(run()) }
func run() int {
	ip := flag.String("camera", "", "private camera IPv4 address")
	list := flag.Bool("list", false, "list originals without copying")
	dry := flag.Bool("dry-run", false, "show planned copies without writing")
	raw := flag.Bool("raw-only", false, "select RW2 originals")
	jpg := flag.Bool("jpeg-only", false, "select JPEG originals")
	verbose := flag.Bool("verbose", false, "show media profiles and sizes")
	version := flag.Bool("version", false, "print version")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: lumixcopy [options] DESTINATION | lumixcopy --list [options]\nDefault: copy RAW and JPEG originals.")
		flag.PrintDefaults()
	}
	flag.Parse()
	fmt.Println("lumixcopy v0.1.4")
	if *version {
		return 0
	}
	if *raw && *jpg || *list && (*dry || flag.NArg() != 0) || !*list && flag.NArg() != 1 {
		flag.Usage()
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	started := time.Now()
	if *ip == "" {
		fmt.Println("Searching for a Lumix camera (up to 8 seconds)...")
	}
	d, err := camera.Find(ctx, *ip)
	if err != nil {
		return fail(2, err)
	}
	c, name, err := camera.Inspect(ctx, d)
	if err != nil {
		return fail(2, err)
	}
	defer c.Close()
	fmt.Printf("Found %q at %s. Approve lumixcopy if prompted.\n", name, d.IP)
	if err = c.Pair(ctx); err != nil {
		return fail(3, err)
	}
	all, issues, err := c.List(ctx, *verbose)
	if errors.Is(err, camera.ErrAccess) {
		return fail(3, err)
	}
	if err != nil {
		return fail(1, err)
	}
	files := selectFiles(all, *raw, *jpg)
	for _, issue := range issues {
		fmt.Fprintln(os.Stderr, "Warning:", issue)
	}
	fmt.Printf("Remote originals: %d selected of %d\n", len(files), len(all))
	if *list {
		for _, f := range files {
			fmt.Printf("%s  %d bytes  %s\n", f.Path(), f.Size, f.Capture.Format(time.DateTime))
		}
		if len(issues) > 0 {
			return 5
		}
		return 0
	}
	return copyFiles(ctx, c, files, flag.Arg(0), *dry, len(issues), started)
}
func selectFiles(all []camera.Original, raw, jpg bool) []camera.Original {
	var files []camera.Original
	for _, o := range all {
		if raw && !strings.HasSuffix(o.Name, ".RW2") || jpg && !strings.HasSuffix(o.Name, ".JPG") {
			continue
		}
		files = append(files, o)
	}
	return files
}

type localFile struct {
	path string
	size int64
}

func inventory(root *os.Root) (map[string][]localFile, error) {
	local := map[string][]localFile{}
	if root == nil {
		return local, nil
	}
	err := fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := strings.ToUpper(d.Name())
		if strings.HasSuffix(name, ".JPEG") {
			name = strings.TrimSuffix(name, ".JPEG") + ".JPG"
		}
		if !strings.HasSuffix(name, ".JPG") && !strings.HasSuffix(name, ".RW2") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		size := info.Size()
		if !info.Mode().IsRegular() {
			size = -1
		}
		local[name] = append(local[name], localFile{path, size})
		return nil
	})
	return local, err
}

type source interface {
	Download(context.Context, camera.Original, *os.Root, camera.Progress) (int64, error)
}

func copyFiles(ctx context.Context, c source, files []camera.Original, dest string, dry bool, conflicts int, start time.Time) int {
	root, err := os.OpenRoot(dest)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fail(1, err)
	}
	if root != nil {
		defer root.Close()
	}
	local, err := inventory(root)
	if err != nil {
		return fail(1, err)
	}
	counts := map[string]int{}
	for _, o := range files {
		counts[o.Name]++
	}
	var todo []camera.Original
	var skipped, done, failed int
	var bytes, planned int64
	for _, o := range files {
		matches := local[o.Name]
		switch {
		case counts[o.Name] > 1 || len(matches) > 1:
			fmt.Println("Conflict: ambiguous name", o.Name)
			conflicts++
		case len(matches) == 0:
			todo = append(todo, o)
			planned += o.Size
		case o.Size > 0 && matches[0].size == o.Size:
			skipped++
		default:
			fmt.Printf("Conflict: %q local=%d remote=%d\n", matches[0].path, matches[0].size, o.Size)
			conflicts++
		}
	}
	fmt.Printf("Local names: %d  New: %d (%d known bytes)\n", len(local), len(todo), planned)
	if root == nil && !dry && len(todo) > 0 {
		if err = os.MkdirAll(dest, 0755); err != nil {
			return fail(1, err)
		}
		root, err = os.OpenRoot(dest)
		if err != nil {
			return fail(1, err)
		}
		defer root.Close()
	}
	meter := newProgress(os.Stdout, todo, planned)
	attempted, consecutive := 0, 0
	accessLost := false
	for i, o := range todo {
		if ctx.Err() != nil {
			failed++
			break
		}
		label := fmt.Sprintf("[%d/%d] %s", i+1, len(todo), o.Path())
		if dry {
			fmt.Println(label, "would copy")
			continue
		}
		attempted++
		meter.label = label
		n, e := c.Download(ctx, o, root, meter.callback())
		if errors.Is(e, fs.ErrExist) {
			conflicts++
			fmt.Println(label, "conflict")
			continue
		}
		if e != nil {
			failed++
			fmt.Println(label, "failed:", e)
			consecutive++
			accessLost = errors.Is(e, camera.ErrAccess)
			if ctx.Err() != nil || accessLost || consecutive >= 3 {
				break
			}
			continue
		}
		consecutive = 0
		done++
		bytes += n
		fmt.Printf("%s  %d bytes OK\n", meter.complete(n), n)
	}
	fmt.Printf("Transferred: %d (%d bytes)  Skipped: %d  Conflicts: %d  Errors: %d  Elapsed: %s\n", done, bytes, skipped, conflicts, failed, time.Since(start).Round(time.Second))
	if !dry && attempted < len(todo) {
		fmt.Printf("Not attempted: %d. Run again to resume.\n", len(todo)-attempted)
	}
	if accessLost {
		return 3
	}
	if failed > 0 {
		return 4
	}
	if conflicts > 0 {
		return 5
	}
	return 0
}
func fail(code int, err error) int { fmt.Fprintln(os.Stderr, err); return code }

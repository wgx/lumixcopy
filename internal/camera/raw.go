package camera

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (o Original) Path() string { return filepath.Join("DCIM", o.Name[1:4]+"_PANA", o.Name) }

const maxSize = 128 << 20

func (c *Client) Download(ctx context.Context, o Original, root *os.Root, report Progress) (int64, error) {
	if o.Size < 0 || o.Size > maxSize {
		return 0, fmt.Errorf("invalid size %d", o.Size)
	}
	path := o.Path()
	if err := root.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return 0, err
	}
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(time.Second):
			}
		}
		if last = c.refresh(ctx, o); last != nil {
			if errors.Is(last, ErrAccess) {
				return 0, last
			}
			continue
		}
		var n int64
		n, last = c.fetch(ctx, o, root, report)
		if errors.Is(last, errForbidden) {
			if attempt > 0 {
				return 0, fmt.Errorf("%w: download still forbidden after renewal (HTTP 403)", ErrAccess)
			}
			if err := c.renew(ctx); err != nil {
				return 0, err
			}
			continue
		}
		var local *os.PathError
		if last == nil || errors.As(last, &local) || errors.Is(last, os.ErrExist) {
			return n, last
		}
	}
	return 0, last
}
func (c *Client) fetch(ctx context.Context, o Original, root *os.Root, report Progress) (int64, error) {
	hc := *c.http
	hc.Timeout = 2 * time.Minute
	req, err := http.NewRequestWithContext(ctx, "GET", o.URL, nil)
	if err != nil {
		return 0, err
	}
	c.headers(req)
	req.Header.Set("Accept-Encoding", "identity")
	req.Close = true
	resp, err := hc.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		return 0, errForbidden
	}
	size := o.Size
	if size == 0 {
		size = resp.ContentLength
	}
	if resp.StatusCode != 200 || size <= 0 || size > maxSize || resp.ContentLength >= 0 && resp.ContentLength != size {
		return 0, fmt.Errorf("HTTP %d, expected %d bytes, response length %d", resp.StatusCode, o.Size, resp.ContentLength)
	}
	out := o.Path()
	tmp := out + "." + rand.Text() + ".partial"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return 0, err
	}
	defer root.Remove(tmp)
	defer f.Close()
	var dest io.Writer = f
	if report != nil {
		report(0, size)
		defer report(0, 0)
		dest = &progressWriter{out: f, total: size, report: report}
	}
	n, err := io.Copy(dest, io.LimitReader(resp.Body, size+1))
	if err != nil {
		return 0, fmt.Errorf("after %d bytes: %w", n, err)
	}
	if n != size {
		return 0, fmt.Errorf("received %d of %d", n, size)
	}
	if err = f.Sync(); err != nil {
		return 0, err
	}
	if strings.HasSuffix(o.Name, ".RW2") {
		err = verifyRW2(f, n)
	} else {
		err = verifyJPEG(f, n)
	}
	if err != nil {
		return 0, err
	}
	if err = f.Close(); err != nil {
		return 0, err
	}
	if !o.Capture.IsZero() {
		if err = root.Chtimes(tmp, time.Now(), o.Capture); err != nil {
			return 0, err
		}
	}
	if err = ctx.Err(); err != nil {
		return 0, err
	}
	// NTFS hard-link creation publishes atomically and fails if out already exists.
	if err = root.Link(tmp, out); err != nil {
		return 0, err
	}
	return n, nil
}

// Some camera JPEGs include padding after EOI. Decode the entire scan to
// detect truncation while preserving every original byte on disk.
func verifyJPEG(f io.ReaderAt, n int64) error {
	cfg, err := jpeg.DecodeConfig(io.NewSectionReader(f, 0, n))
	if err != nil {
		return err
	}
	if cfg.Width*cfg.Height < 1000000 || cfg.Width > 6000 || cfg.Height > 6000 || cfg.Width*cfg.Height > 24000000 {
		return fmt.Errorf("unexpected JPEG dimensions %dx%d", cfg.Width, cfg.Height)
	}
	_, err = jpeg.Decode(io.NewSectionReader(f, 0, n))
	return err
}
func verifyRW2(f io.ReaderAt, size int64) error {
	var b [12]byte
	if _, err := f.ReadAt(b[:8], 0); err != nil {
		return err
	}
	le := binary.LittleEndian
	off := int64(le.Uint32(b[4:]))
	if string(b[:4]) != "IIU\x00" || off < 8 || off > size-6 {
		return fmt.Errorf("invalid RW2 header")
	}
	if _, err := f.ReadAt(b[:2], off); err != nil {
		return err
	}
	count := int64(le.Uint16(b[:]))
	if count == 0 || off+6+12*count > size {
		return fmt.Errorf("invalid RW2 directory")
	}
	var width, height, data int64
	var makeOK, modelOK bool
	for i := int64(0); i < count; i++ {
		if _, err := f.ReadAt(b[:], off+2+12*i); err != nil {
			return err
		}
		value := int64(le.Uint32(b[8:]))
		switch le.Uint16(b[:]) {
		case 2:
			width = value
		case 3:
			height = value
		case 0x118:
			data = value
		case 0x10f, 0x110:
			var s [9]byte
			if _, err := f.ReadAt(s[:], value); err != nil {
				return err
			}
			if le.Uint16(b[:]) == 0x10f {
				makeOK = string(s[:]) == "Panasonic"
			} else {
				modelOK = string(s[:8]) == "DC-G100D"
			}
		}
	}
	if !makeOK || !modelOK || width < 1000 || height < 1000 || width > 10000 || height > 10000 || data < off+6+12*count || size-data < width*height/4 {
		return fmt.Errorf("invalid G100D sensor data or metadata")
	}
	return nil
}

// Progress receives absolute bytes written for this attempt. A zero total
// tells the caller to clear the temporary display before retry or completion.
type Progress func(written, total int64)

type progressWriter struct {
	out            io.Writer
	written, total int64
	report         Progress
}

func (w *progressWriter) Write(p []byte) (int, error) {
	n, err := w.out.Write(p)
	w.written += int64(n)
	w.report(w.written, w.total)
	return n, err
}

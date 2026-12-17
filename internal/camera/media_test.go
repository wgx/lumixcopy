package camera

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRepresentations(t *testing.T) {
	c := Client{ip: "192.168.1.113"}
	raw := didlRes{URL: "/DO01030393.RAW", Protocol: "http-get:*:application/octet-stream;PANASONIC.COM_PN=CAM_RAW"}
	jpg := didlRes{URL: "/DO01030393.JPG", Protocol: "http-get:*:image/jpeg:DLNA.ORG_PN=JPEG_LRG;PANASONIC.COM_PN=CAM_ORG"}
	preview := didlRes{URL: "/DL01030393.JPG", Protocol: "http-get:*:image/jpeg:DLNA.ORG_PN=JPEG_MED"}
	item := didlItem{ID: "01030393", Title: "103-0393"}
	for _, tc := range []struct {
		res  []didlRes
		want string
	}{
		{[]didlRes{preview, raw}, "P1030393.RW2"}, {[]didlRes{jpg, raw, preview}, "P1030393.JPG P1030393.RW2"}, {[]didlRes{jpg}, "P1030393.JPG"}, {[]didlRes{preview}, ""}} {
		item.Res = tc.res
		fs, e := c.originals(item, 0)
		var names []string
		for _, f := range fs {
			names = append(names, f.Name)
		}
		if e != nil || strings.Join(names, " ") != tc.want {
			t.Fatal(fs, e)
		}
	}
	item.Res = []didlRes{raw}
	item.Title = "../103-0393"
	if _, e := c.originals(item, 0); e == nil {
		t.Fatal("traversal")
	}
	item.Title = "103-0393"
	item.Res[0].URL = "http://example.org/DO01030393.RAW"
	if _, e := c.originals(item, 0); e == nil {
		t.Fatal("external request")
	}
}
func TestAtomic(t *testing.T) {
	var buf bytes.Buffer
	if e := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 1200, 900)), nil); e != nil {
		t.Fatal(e)
	}
	good := buf.Bytes()
	if verifyRW2(bytes.NewReader(good), int64(len(good))) == nil {
		t.Fatal("accepted JPEG as RAW")
	}
	o := Original{Name: "P1030393.JPG", Size: int64(len(good)), URL: "http://192.168.1.113:50001/DO01030393.JPG", Capture: time.Unix(1700000000, 0)}
	root, e := os.OpenRoot(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	if e = root.MkdirAll(filepath.Dir(o.Path()), 0755); e != nil {
		t.Fatal(e)
	}
	var body []byte
	var failure error
	c := Client{http: &http.Client{Transport: mock(func(r *http.Request) (*http.Response, error) {
		if failure != nil {
			return nil, failure
		}
		return &http.Response{Body: io.NopCloser(bytes.NewReader(body)), StatusCode: 200, ContentLength: o.Size}, nil
	})}}
	for _, failure = range []error{context.DeadlineExceeded, io.ErrUnexpectedEOF, nil} {
		body = good[:42]
		if _, e = c.fetch(context.Background(), o, root, nil); e == nil {
			t.Fatal("accepted partial")
		}
		if _, e = root.Stat(o.Path()); !os.IsNotExist(e) {
			t.Fatal("published partial")
		}
	}
	body = good
	if _, e = c.fetch(context.Background(), o, root, nil); e != nil {
		t.Fatal(e)
	}
	if _, e = c.fetch(context.Background(), o, root, nil); !errors.Is(e, os.ErrExist) {
		t.Fatal("no conflict", e)
	}
	data, e := root.ReadFile(o.Path())
	if e != nil || !bytes.Equal(data, good) {
		t.Fatal("bytes changed")
	}
	info, e := root.Stat(o.Path())
	if e != nil || !info.ModTime().Equal(o.Capture) {
		t.Fatal("timestamp")
	}
}
func TestLiveSample(t *testing.T) {
	p := os.Getenv("LUMIX_TEST_RW2")
	if p == "" {
		t.Skip("optional direct sample")
	}
	f, e := os.Open(p)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		t.Fatal(e)
	}
	if e = verifyRW2(f, info.Size()); e != nil {
		t.Fatal(e)
	}
}
func TestJPEGTrailer(t *testing.T) {
	var buf bytes.Buffer
	if e := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 1200, 900)), nil); e != nil {
		t.Fatal(e)
	}
	b := buf.Bytes()
	if verifyJPEG(bytes.NewReader(b), int64(len(b)-10)) == nil {
		t.Fatal("accepted truncated scan")
	}
	padded := append(b, bytes.Repeat([]byte{37}, 153)...)
	if e := verifyJPEG(bytes.NewReader(padded), int64(len(padded))); e != nil {
		t.Fatal(e)
	}
}

func TestG100DPair(t *testing.T) {
	c := Client{ip: "192.168.1.2"}
	const blob = "http-get:*:application/octet-stream;PANASONIC.COM_PN="
	it := didlItem{ID: "01030434", Title: "103-0434", Res: []didlRes{
		{URL: "http://192.168.1.2:50001/DO01030434.JPG", Size: 8375296, Protocol: blob + "CAM_RAW_JPG"},
		{URL: "http://192.168.1.2:50001/DO01030434.RW2", Size: 24185344, Protocol: blob + "CAM_RAW"},
		{URL: "/DT01030434.JPG", Protocol: "http-get:*:image/jpeg:DLNA.ORG_PN=JPEG_TN;PANASONIC.COM_PN=CAM_TN"},
		{URL: "/DL01030434.JPG", Protocol: "http-get:*:image/jpeg:DLNA.ORG_PN=JPEG_MED;PANASONIC.COM_PN=CAM_LRGTN"},
	}}
	for range 2 {
		files, e := c.originals(it, 9)
		if e != nil || len(files) != 2 {
			t.Fatal(files, e)
		}
		for i, f := range files {
			if f.Name != "P1030434"+it.Res[i].URL[len(it.Res[i].URL)-4:] || f.Size != it.Res[i].Size || f.URL != it.Res[i].URL {
				t.Fatal(f)
			}
		}
		it.Res[0], it.Res[1] = it.Res[1], it.Res[0]
	}
	it.Res[0].Protocol = blob + "CAM_RAW_JPG_PREVIEW"
	files, e := c.originals(it, 9)
	if e != nil || len(files) != 1 || files[0].Name != "P1030434.RW2" {
		t.Fatal(files, e)
	}
	it.Res[0].Protocol = blob + "CAM_RAW_JPG"
	it.Res[0].URL = "/DO01030435.JPG"
	if _, e = c.originals(it, 9); e == nil {
		t.Fatal("mismatched companion ID")
	}
}

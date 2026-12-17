package camera

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestBrowseRenewal(t *testing.T) {
	for _, mode := range []string{"accepted", "denied", "still forbidden"} {
		t.Run(mode, func(t *testing.T) {
			pages, pairs := 0, 0
			c := Client{session: "expired", ip: "192.168.1.2", http: &http.Client{Transport: mock(func(r *http.Request) (*http.Response, error) {
				code, body := 200, "ok"
				session := r.Header["X-SESSION_ID"]
				switch r.URL.Path {
				case controlPath:
					pages++
					data, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(data), "<StartingIndex>2</StartingIndex>") || !strings.Contains(string(data), "<RequestedCount>1</RequestedCount>") {
						t.Fatal("wrong retry page")
					}
					if pages == 1 || mode == "still forbidden" {
						code = 403
					} else {
						if len(session) != 1 || session[0] != "fresh" {
							t.Fatal("missing new session")
						}
						body = "<Envelope><Body><BrowseResponse><Result>&lt;DIDL-Lite&gt;&lt;item id='01030411'/&gt;&lt;/DIDL-Lite&gt;</Result><NumberReturned>1</NumberReturned><TotalMatches>9</TotalMatches></BrowseResponse></Body></Envelope>"
					}
				case "/cam.cgi":
					if r.URL.Query().Get("type") == "req_acc" {
						pairs++
						if len(session) != 0 {
							t.Fatal("stale session in pairing request")
						}
						body = "ok,device,mode,0,fresh"
						if mode == "denied" {
							body = "err_reject"
						}
					}
				default:
					t.Fatal(r.URL.Path)
				}
				return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}}
			items, total, e := c.browse(context.Background(), 2, 1)
			if pairs != 1 || pages > 2 {
				t.Fatal(pairs, pages)
			}
			if mode == "accepted" {
				if e != nil || len(items) != 1 || items[0].ID != "01030411" || total != 9 {
					t.Fatal(items, total, e)
				}
			} else if !errors.Is(e, ErrAccess) {
				t.Fatal(e)
			}
		})
	}
}

// Simulate a nine-shot card that refuses Browse after every two downloads.
func TestNineShots(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 1200, 900)), nil); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	grants, downloads, left := 0, 0, 0
	c := Client{ip: "192.168.1.2", http: &http.Client{Transport: mock(func(r *http.Request) (*http.Response, error) {
		status, body := 200, "ok"
		switch r.URL.Path {
		case "/cam.cgi":
			if r.URL.Query().Get("type") == "req_acc" {
				grants++
				left = 2
				body = fmt.Sprintf("ok,session%d", grants)
			}
		case controlPath:
			if left == 0 {
				status = 403
				break
			}
			query, _ := io.ReadAll(r.Body)
			count := 1
			if strings.Contains(string(query), "<RequestedCount>50</RequestedCount>") {
				count = 9
			}
			var items strings.Builder
			for i := downloads; i < downloads+count; i++ {
				fmt.Fprintf(&items, `<item id="0103%04d"><title>103-%04d</title><res size="%d" protocolInfo="http-get:*:image/jpeg:DLNA.ORG_PN=JPEG_LRG;PANASONIC.COM_PN=CAM_ORG">/DO0103%04d.JPG</res></item>`, i+1, i+1, buf.Len(), i+1)
			}
			body = fmt.Sprintf("<Envelope><Body><BrowseResponse><Result>%s</Result><NumberReturned>%d</NumberReturned><TotalMatches>9</TotalMatches></BrowseResponse></Body></Envelope>", url.QueryEscape("<DIDL-Lite>"+items.String()+"</DIDL-Lite>"), count)
		default:
			if r.URL.Path != fmt.Sprintf("/DO0103%04d.JPG", downloads+1) || left < 1 {
				t.Fatal("unexpected download", r.URL.Path)
			}
			left--
			downloads++
			body = buf.String()
		}
		return &http.Response{StatusCode: status, ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	ctx := context.Background()
	if err := c.Pair(ctx); err != nil {
		t.Fatal(err)
	}
	files, issues, err := c.List(ctx, false)
	if err != nil || len(issues) != 0 || len(files) != 9 {
		t.Fatal(issues, err)
	}
	for _, o := range files {
		var last int64
		cleared := false
		report := func(n, size int64) {
			if size == 0 {
				cleared = true
				return
			}
			if n < last || size != o.Size || n > size {
				t.Fatalf("bad progress %d/%d", n, size)
			}
			last = n
		}
		if _, err := c.Download(ctx, o, root, report); err != nil {
			t.Fatal(o.Name, err)
		}
		if !cleared || last != o.Size {
			t.Fatal("missing progress", last, cleared)
		}
	}
	if downloads != 9 || grants != 5 {
		t.Fatal(downloads, grants)
	}
}

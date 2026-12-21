package camera

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestBracketListing(t *testing.T) {
	for _, mismatch := range []bool{false, true} {
		calls := 0
		c := Client{ip: "192.168.1.2", http: &http.Client{Transport: mock(func(r *http.Request) (*http.Response, error) {
			calls++
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "<StartingIndex>14</StartingIndex>") {
				t.Fatal("lost global index")
			}
			data := `<container id="01030456DIR" childCount="11"><title>103-0456</title></container>`
			if calls == 2 {
				if !strings.Contains(string(b), "<ObjectID>01030456DIR</ObjectID>") {
					t.Fatal("missing group ID")
				}
				data = `<item id="01030456"><title>103-0456</title></item>`
				if mismatch {
					data = strings.ReplaceAll(data, "0456", "0457")
				}
			}
			body := "<Envelope><Body><BrowseResponse><Result>" + url.QueryEscape("<DIDL-Lite>"+data+"</DIDL-Lite>") + "</Result><NumberReturned>1</NumberReturned><TotalMatches>25</TotalMatches></BrowseResponse></Body></Envelope>"
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}}
		items, n, err := c.browse(context.Background(), 14, 1)
		if calls != 2 || (err != nil) != mismatch {
			t.Fatal(calls, err)
		}
		if !mismatch && (n != 25 || len(items) != 1 || items[0].ID != "01030456") {
			t.Fatal(items, n)
		}
	}
}

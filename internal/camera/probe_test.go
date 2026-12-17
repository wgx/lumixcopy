package camera

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type mock func(*http.Request) (*http.Response, error)

func (m mock) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }
func TestProbe(t *testing.T) {
	const didl = `<DIDL-Lite><item id="01002205"><title>100-2205</title><res size="24000000" protocolInfo="http-get:*:application/octet-stream;PANASONIC.COM_PN=CAM_RAW">http://192.168.1.2:50001/DO01002205.RW2</res></item></DIDL-Lite>`
	c := Client{ip: "192.168.1.2", http: &http.Client{Transport: mock(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case description:
			body = "<root><device><modelName>LUMIX</modelName><modelNumber>DC-G100D</modelNumber><UDN>uuid:test</UDN></device></root>"
		case "/cam.cgi":
			body = "ok,device,mode,0,123"
		case controlPath:
			if r.Header["X-SESSION_ID"][0] != "123" || r.Method != "POST" {
				t.Fatal("bad browse request")
			}
			body = "<Envelope><Body><BrowseResponse><Result>" + url.QueryEscape(didl) + "</Result><NumberReturned>1</NumberReturned><TotalMatches>1</TotalMatches></BrowseResponse></Body></Envelope>"
		default:
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	defer c.Close()
	ctx := context.Background()
	if err := c.describe(ctx, "http://"+c.ip+":60606"+description); err != nil || c.model != "DC-G100D" {
		t.Fatal(c.model, err)
	}
	if err := c.Pair(ctx); err != nil {
		t.Fatal(err)
	}
	items, issues, err := c.List(ctx, false)
	if err != nil || len(issues) != 0 || len(items) != 1 || items[0].Size != 24000000 {
		t.Fatal(items, issues, err)
	}
}
func TestInvalid(t *testing.T) {
	for _, ip := range []string{"example.com", "8.8.8.8", "192.168.1.1/../x", "127.0.0.1"} {
		if _, err := Find(context.Background(), ip); err == nil {
			t.Fatal(ip)
		}
	}
	if _, err := parseDIDL("<broken"); err == nil {
		t.Fatal("malformed XML")
	}
}
func TestDescription(t *testing.T) {
	ip := "192.168.54.1"
	if !validLocation(ip, "http://192.168.54.1:60606/A0C9/Server0/ddd") {
		t.Error("camera-specific path rejected")
	}
	for _, s := range []string{"http://192.168.54.2:60606/A0C9/Server0/ddd", "http://192.168.54.1:60606/../Server0/ddd", "http://192.168.54.1:60606/Lumix/Server0/ddd?x"} {
		if validLocation(ip, s) {
			t.Error(s)
		}
	}
}

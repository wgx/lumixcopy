// Adapted from kupic, Copyright (c) 2026 KhalidFinny. See KUPIC-LICENSE.txt.
package camera

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (c *Client) playback(ctx context.Context) error {
	for _, step := range []struct {
		name   string
		params url.Values
	}{
		{"client name", url.Values{"mode": {"setsetting"}, "type": {"device_name"}, "value": {"lumixcopy"}}},
		{"status", url.Values{"mode": {"getstate"}}},
		{"playback", url.Values{"mode": {"camcmd"}, "value": {"playmode"}}},
	} {
		body, err := c.camcgi(ctx, step.params)
		if err != nil {
			return fmt.Errorf("%s: %w", step.name, err)
		}
		var reply struct {
			Result string `xml:"result"`
		}
		status, _, _ := strings.Cut(strings.TrimSpace(string(body)), ",")
		if xml.Unmarshal(body, &reply) == nil {
			status = reply.Result
		}
		if status != "ok" {
			fmt.Printf("Camera %s reply: %q\n", step.name, status[:min(32, len(status))])
		}
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Second):
		return nil
	}
}

// browse reads one page of the card's content directory.
func (c *Client) browse(ctx context.Context, start, count int) ([]didlItem, int, error) {
	body := fmt.Sprintf(browseEnvelope, "*", start, count, "")
	// Both reference clients hardcode this path on the UPnP port, and it is
	// the one the camera answered.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://"+c.ip+":"+upnpPort+controlPath, strings.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPACTION", `"urn:schemas-upnp-org:service:ContentDirectory:1#Browse"`)

	c.headers(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("read the camera's card: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusOK {
		// The camera explains itself in the body, and without it a 500 is
		// impossible to tell from a bad URL or a bad session.
		return nil, 0, fmt.Errorf("the camera answered %s listing the card: %s",
			resp.Status, http.StatusText(resp.StatusCode))
	}

	var env struct {
		Body struct {
			Browse struct {
				Result         string `xml:"Result"`
				NumberReturned int    `xml:"NumberReturned"`
				TotalMatches   *int   `xml:"TotalMatches"`
			} `xml:"BrowseResponse"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(raw, &env); err != nil {
		return nil, 0, fmt.Errorf("read the camera's answer: %w", err)
	}
	if env.Body.Browse.TotalMatches == nil {
		return nil, 0, fmt.Errorf("missing total")
	}
	if env.Body.Browse.Result == "" && *env.Body.Browse.TotalMatches == 0 {
		return nil, 0, nil
	}
	if env.Body.Browse.Result == "" {
		return nil, 0, fmt.Errorf("missing Browse result")
	}
	items, err := parseDIDL(env.Body.Browse.Result)
	if err != nil {
		return nil, 0, err
	}
	if env.Body.Browse.NumberReturned != len(items) {
		return nil, 0, fmt.Errorf("incomplete page")
	}
	return items, *env.Body.Browse.TotalMatches, nil
}

// didlItem is one item of a content directory answer.
type didlItem struct {
	Class string    `xml:"class"`
	ID    string    `xml:"id,attr"`
	Title string    `xml:"title"`
	Date  string    `xml:"date"`
	Res   []didlRes `xml:"res"`
}

// didlRes is one file of an item.
type didlRes struct {
	Protocol string `xml:"protocolInfo,attr"`
	Size     int64  `xml:"size,attr"`
	URL      string `xml:",chardata"`
}

// parseDIDL turns the content directory's answer into its items.
func parseDIDL(result string) ([]didlItem, error) {
	var didl struct {
		Items []didlItem `xml:"item"`
	}
	if err := xml.Unmarshal([]byte(decodeDIDL(result)), &didl); err != nil {
		return nil, fmt.Errorf("read the card's contents: %w", err)
	}
	return didl.Items, nil
}

func decodeDIDL(result string) string {
	if !strings.Contains(strings.ToLower(result), "%3c") {
		return result
	}
	if decoded, err := url.QueryUnescape(result); err == nil {
		return decoded
	}
	return result
}

const browseEnvelope = `<?xml version="1.0" encoding="utf-8"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">
  <s:Body>
    <u:Browse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1" xmlns:pana="urn:schemas-panasonic-com:pana">
      <ObjectID>0</ObjectID>
      <BrowseFlag>BrowseDirectChildren</BrowseFlag>
      <Filter>%s</Filter>
      <StartingIndex>%d</StartingIndex>
      <RequestedCount>%d</RequestedCount>
      <SortCriteria></SortCriteria>
      <pana:X_FromCP>LumixLink2.0</pana:X_FromCP>
      <pana:X_Filter>%s</pana:X_Filter>
    </u:Browse>
  </s:Body>
</s:Envelope>`

// Adapted from kupic, Copyright (c) 2026 KhalidFinny. See KUPIC-LICENSE.txt.
package camera

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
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

var errForbidden = errors.New("camera refused access (HTTP 403)")
var ErrAccess = errors.New("camera access lost")

// A G100D can exhaust the Browse grant after several successful transfers.
// Renew once, without replaying the previous session ID, then retry the same page.
func (c *Client) renew(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Renewing camera access. Approve lumixcopy if prompted.")
	if err := c.Pair(ctx); err != nil {
		return fmt.Errorf("%w: %w", ErrAccess, err)
	}
	if err := c.playback(ctx); err != nil {
		return fmt.Errorf("%w: %w", ErrAccess, err)
	}
	return nil
}
func (c *Client) browse(ctx context.Context, start, count int) ([]didlItem, int, error) {
	items, total, err := c.browseOnce(ctx, start, count)
	if !errors.Is(err, errForbidden) {
		return items, total, err
	}
	if err = c.renew(ctx); err != nil {
		return nil, 0, err
	}
	items, total, err = c.browseOnce(ctx, start, count)
	if errors.Is(err, errForbidden) {
		return nil, 0, fmt.Errorf("%w: listing still forbidden after renewal (HTTP 403)", ErrAccess)
	}
	return items, total, err
}

func (c *Client) browseOnce(ctx context.Context, start, count int) ([]didlItem, int, error) {
	items, total, err := c.browsePage(ctx, start, count, "0")
	if err != nil {
		return nil, 0, err
	}
	// The G100D represents each bracket frame as a DIR container at the root.
	// Browsing a group returns the flat card at the same global offsets.
	group := ""
	for _, it := range items {
		if it.XMLName.Local != "container" {
			continue
		}
		m := titlePattern.FindStringSubmatch(it.Title)
		if m == nil || it.ID != "0"+m[1]+m[2]+"DIR" {
			return nil, 0, fmt.Errorf("unrecognised camera group %q", it.Title)
		}
		if group == "" {
			group = it.ID
		}
	}
	if group == "" {
		return items, total, nil
	}
	flat, n, err := c.browsePage(ctx, start, count, group)
	if err != nil {
		return nil, 0, err
	}
	if n != total || len(flat) != len(items) {
		return nil, 0, fmt.Errorf("camera group count changed at index %d", start)
	}
	for i, it := range items {
		if flat[i].XMLName.Local != "item" || flat[i].Title != it.Title || flat[i].ID != strings.TrimSuffix(it.ID, "DIR") {
			return nil, 0, fmt.Errorf("camera group mismatch at index %d", start+i)
		}
	}
	return flat, total, nil
}

func (c *Client) browsePage(ctx context.Context, start, count int, objectID string) ([]didlItem, int, error) {
	body := fmt.Sprintf(browseEnvelope, objectID, "*", start, count, "")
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
	if resp.StatusCode == http.StatusForbidden {
		return nil, 0, errForbidden
	}
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("listing the card: %s", resp.Status)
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
	XMLName xml.Name
	Class   string    `xml:"class"`
	ID      string    `xml:"id,attr"`
	Title   string    `xml:"title"`
	Date    string    `xml:"date"`
	Res     []didlRes `xml:"res"`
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
		Items []didlItem `xml:",any"`
	}
	if err := xml.Unmarshal([]byte(decodeDIDL(result)), &didl); err != nil {
		return nil, fmt.Errorf("read the card's contents: %w", err)
	}
	for _, it := range didl.Items {
		if it.XMLName.Local != "item" && it.XMLName.Local != "container" {
			return nil, fmt.Errorf("unexpected listing element %q", it.XMLName.Local)
		}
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
      <ObjectID>%s</ObjectID>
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

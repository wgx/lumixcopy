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

// The camera's control interface answers on port 80, its UPnP server — the
// device description and the content directory — on 60606, and the files it
// offers on 50001.
const (
	camCgiPath  = "/cam.cgi"
	camPort     = "80"
	upnpPort    = "60606"
	filePort    = "50001"
	controlPath = "/Server0/CDS_control"
)

// How long to keep asking the camera for a session, and how often. A camera
// that has just been woken is busy for a few seconds.
const (
	sessionWait  = 20 * time.Second
	sessionRetry = 500 * time.Millisecond
)

// Client is a session with a Lumix camera over Wi-Fi.
type Client struct {
	ip      string
	session string
	udn     string
	model   string
	http    *http.Client
}

// the model names the camera.
func (c *Client) describe(ctx context.Context, location string) error {
	body, err := c.get(ctx, location)
	if err != nil {
		return err
	}
	var doc struct {
		Device struct {
			ModelNumber  string `xml:"modelNumber"`
			FriendlyName string `xml:"friendlyName"`
			ModelName    string `xml:"modelName"`
			UDN          string `xml:"UDN"`
		} `xml:"device"`
	}
	if err := xml.Unmarshal(body, &doc); err != nil {
		return fmt.Errorf("read the camera description: %w", err)
	}
	c.udn = strings.TrimPrefix(doc.Device.UDN, "uuid:")
	c.model = doc.Device.ModelName
	if doc.Device.ModelNumber != "" {
		c.model = doc.Device.ModelNumber
	}
	if c.model == "" {
		c.model = doc.Device.FriendlyName
	}
	if c.udn == "" {
		return fmt.Errorf("the camera at %s did not describe itself", c.ip)
	}
	return nil
}

// camcgi calls the camera's control interface, which answers on port 80.
func (c *Client) camcgi(ctx context.Context, params url.Values) ([]byte, error) {
	return c.get(ctx, "http://"+c.ip+":"+camPort+camCgiPath+"?"+params.Encode())
}

// get fetches an absolute URL from the camera.
func (c *Client) get(ctx context.Context, target string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	c.headers(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("reach the camera at %s: %w", c.ip, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the camera answered %s for %s", resp.Status, req.URL.Path)
	}
	return body, nil
}

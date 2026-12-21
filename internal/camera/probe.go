package camera

import (
	"context"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

const description = "/Lumix/Server0/ddd"

var devicePath = regexp.MustCompile(`^/[a-zA-Z0-9_-]{1,64}/Server0/ddd$`)

func validLocation(ip, location string) bool {
	a, err := netip.ParseAddr(ip)
	return err == nil && a.Is4() && (a.IsPrivate() || a.IsLinkLocalUnicast()) && devicePath.MatchString(strings.TrimPrefix(location, "http://"+ip+":60606")) && strings.HasPrefix(location, "http://"+ip+":60606/")
}
func Find(ctx context.Context, ip string) (Device, error) {
	if ip != "" {
		d := Device{ip, "http://" + ip + ":60606" + description}
		if !validLocation(ip, d.Location) {
			return Device{}, fmt.Errorf("expected a private IPv4 address")
		}
		return d, nil
	}
	ds, err := Discover(ctx, discoveryWait)
	if err != nil {
		return Device{}, err
	}
	if len(ds) == 0 {
		return Device{}, fmt.Errorf("no Lumix camera found after %s. Check Remote Shooting & View and Wi-Fi, or use --camera IP", discoveryWait)
	}
	if len(ds) != 1 {
		return Device{}, fmt.Errorf("found %d Lumix devices, specify --camera IP", len(ds))
	}
	return ds[0], nil
}
func Inspect(ctx context.Context, d Device) (*Client, string, error) {
	if !validLocation(d.IP, d.Location) {
		return nil, "", fmt.Errorf("invalid camera address")
	}
	c := &Client{ip: d.IP, http: &http.Client{Timeout: 6 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if err := c.describe(ctx, d.Location); err != nil {
		return nil, "", err
	}
	if !strings.EqualFold(strings.TrimSpace(c.model), "DC-G100D") {
		return nil, "", fmt.Errorf("unexpected model %q", c.model)
	}
	return c, c.model, nil
}
func (c *Client) headers(r *http.Request) {
	if c.session != "" {
		r.Header["X-SESSION_ID"] = []string{c.session}
	}
}
func (c *Client) Close() { c.http.CloseIdleConnections(); c.session = "" }
func (c *Client) Pair(ctx context.Context) error {
	c.session = ""
	ctx, cancel := context.WithTimeout(ctx, sessionWait)
	defer cancel()
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	id := sha256.Sum256([]byte("lumixcopy/" + host))
	params := url.Values{"mode": {"accctrl"}, "type": {"req_acc"}, "value": {fmt.Sprintf("4D454930-0100-1000-8001-%x", id[:6])}, "value2": {"lumixcopy"}}
	for {
		body, err := c.camcgi(ctx, params)
		if err != nil {
			return err
		}
		fields := strings.Split(strings.TrimSpace(string(body)), ",")
		status := fields[0]
		if strings.HasPrefix(status, "<") {
			var reply struct {
				Result string `xml:"result"`
			}
			if xml.Unmarshal(body, &reply) != nil {
				return fmt.Errorf("invalid pairing reply")
			}
			status = reply.Result
		}
		switch status {
		case "ok":
			if !strings.HasPrefix(fields[0], "<") && len(fields) >= 5 {
				c.session = fields[4]
			} else if !strings.HasPrefix(fields[0], "<") && len(fields) == 2 {
				c.session = fields[1]
			}
			return nil
		case "err_busy", "ok_under_research", "ok_under_research_no_msg":
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(sessionRetry):
			}
		default:
			return fmt.Errorf("access refused (%q)", status[:min(60, len(status))])
		}
	}
}

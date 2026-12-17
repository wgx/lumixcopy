package camera

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type Original struct {
	Name, URL, Protocol string
	Size                int64
	Capture             time.Time
	index               int
}

var titlePattern = regexp.MustCompile("^([1-9][0-9]{2})-([0-9]{4})$")

func (c *Client) originals(it didlItem, index int) ([]Original, error) {
	var out []Original
	for _, r := range it.Res {
		base := "http://" + c.ip + ":50001"
		path := strings.TrimPrefix(strings.TrimSpace(r.URL), base)
		p := strings.ToUpper(r.Protocol)
		profile := panasonicProfile(p)
		raw := profile == "CAM_RAW"
		jpg := strings.Contains(p, "IMAGE/JPEG") || profile == "CAM_RAW_JPG"
		if !raw && !jpg {
			if strings.HasSuffix(strings.ToUpper(path), ".RAW") || strings.HasSuffix(strings.ToUpper(path), ".RW2") {
				return nil, fmt.Errorf("unrecognised RAW profile on %q", it.Title)
			}
			continue
		}
		if strings.HasPrefix(path, "/DT") || strings.HasPrefix(path, "/DL") {
			continue
		}
		m := titlePattern.FindStringSubmatch(it.Title)
		if m == nil || it.ID != "0"+m[1]+m[2] {
			return nil, fmt.Errorf("ambiguous item %q title %q", it.ID, it.Title)
		}
		ext := ".JPG"
		expected := "/DO" + it.ID
		switch {
		case raw && !jpg && (path == expected+".RAW" || path == expected+".RW2"):
			ext = ".RW2"
		case jpg && (profile == "CAM_ORG" || profile == "CAM_RAW_JPG") && !raw && path == expected+".JPG" && !strings.Contains(p, "JPEG_TN") && !strings.Contains(p, "CAM_TN") && !strings.Contains(p, "LRGTN") && !strings.Contains(p, "JPEG_MED") && !strings.Contains(p, "DLNA.ORG_CI=1"):
		default:
			return nil, fmt.Errorf("unrecognised representation for %q", it.Title)
		}
		t, _ := time.ParseInLocation("2006-01-02T15:04:05", it.Date, time.Local)
		if t.IsZero() {
			t, _ = time.Parse(time.RFC3339, it.Date)
		}
		out = append(out, Original{"P" + m[1] + m[2] + ext, base + path, r.Protocol, r.Size, t, index})
	}
	return out, nil
}
func (c *Client) List(ctx context.Context, verbose bool) ([]Original, []error, error) {
	if err := c.playback(ctx); err != nil {
		return nil, nil, err
	}
	var files []Original
	var issues []error
	total := -1
	for start := 0; total < 0 || start < total; {
		items, n, err := c.browse(ctx, start, 50)
		if err != nil {
			return nil, nil, err
		}
		if n < 0 || n > 1000000 || total >= 0 && n != total || start+len(items) > n || len(items) == 0 && start < n {
			return nil, nil, fmt.Errorf("inconsistent listing at item %d, total %d", start, n)
		}
		total = n
		for _, it := range items {
			if verbose {
				for _, r := range it.Res {
					fmt.Printf("%q %q %d bytes\n", it.Title, r.Protocol, r.Size)
				}
			}
			originals, e := c.originals(it, start)
			if e != nil {
				issues = append(issues, e)
			} else if len(originals) == 0 && !strings.Contains(strings.ToLower(it.Class), "video") {
				issues = append(issues, fmt.Errorf("no recognised original for %q", it.Title))
			} else {
				files = append(files, originals...)
			}
			start++
		}
	}
	return files, issues, nil
}

// Refresh the camera's download grant and verify that the item hasn't moved.
func (c *Client) refresh(ctx context.Context, o Original) error {
	items, _, err := c.browse(ctx, o.index, 1)
	if err != nil {
		return err
	}
	for _, it := range items {
		fs, e := c.originals(it, o.index)
		if e != nil {
			continue
		}
		for _, f := range fs {
			if f == o {
				return nil
			}
		}
	}
	return fmt.Errorf("camera listing changed for %s", o.Name)
}

// Paired JPEGs use application/octet-stream with CAM_RAW_JPG on the
// G100D. A substring match for CAM_RAW would misclassify them as RAW.
func panasonicProfile(protocol string) string {
	for _, param := range strings.FieldsFunc(protocol, func(r rune) bool { return r == ':' || r == ';' }) {
		if name, ok := strings.CutPrefix(strings.TrimSpace(param), "PANASONIC.COM_PN="); ok {
			return name
		}
	}
	return ""
}

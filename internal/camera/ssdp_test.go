package camera

import (
	"context"
	"net"
	"os"
	"testing"
	"time"
)

type fakeSSDP struct {
	net.PacketConn
	deadlines         []time.Time
	writes, respondAt int
}

func (f *fakeSSDP) SetDeadline(d time.Time) error             { f.deadlines = append(f.deadlines, d); return nil }
func (f *fakeSSDP) WriteTo(b []byte, _ net.Addr) (int, error) { f.writes++; return len(b), nil }
func (f *fakeSSDP) ReadFrom(b []byte) (int, net.Addr, error) {
	if len(f.deadlines) != f.respondAt {
		return 0, nil, os.ErrDeadlineExceeded
	}
	f.respondAt = 0
	return copy(b, "HTTP/1.1 200 OK\r\nLOCATION: http://192.168.1.249:60606/Lumix/Server0/ddd\r\n\r\n"), &net.UDPAddr{IP: net.ParseIP("192.168.1.249")}, nil
}
func TestDiscoveryRetry(t *testing.T) {
	for _, tc := range []struct{ response, rounds, devices int }{{1, 1, 1}, {2, 2, 1}, {0, 2, 0}} {
		f := &fakeSSDP{respondAt: tc.response}
		ds, e := searchSSDP(context.Background(), f, &net.UDPAddr{}, discoveryWait)
		if e != nil || len(ds) != tc.devices || f.writes != 3*tc.rounds || len(f.deadlines) != tc.rounds {
			t.Fatal(tc, e, ds, f.writes)
		}
		if discoveryWait != 8*time.Second || tc.rounds == 2 && f.deadlines[1].Sub(f.deadlines[0]) != 4*time.Second {
			t.Fatal(f.deadlines)
		}
	}
}

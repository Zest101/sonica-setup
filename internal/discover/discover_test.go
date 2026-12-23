package discover

import (
	"net/netip"
	"testing"
)

func TestBroadcastOf(t *testing.T) {
	for prefix, want := range map[string]string{
		"192.168.1.91/24": "192.168.1.255",
		"10.1.2.3/20":     "10.1.15.255",
		"172.16.0.9/30":   "172.16.0.11",
	} {
		if got := broadcastOf(netip.MustParsePrefix(prefix)); got.String() != want {
			t.Errorf("%s: got %s, want %s", prefix, got, want)
		}
	}
}

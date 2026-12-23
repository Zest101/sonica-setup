package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zest101/sonica-setup/internal/elian"
	"github.com/Zest101/sonica-setup/internal/speaker"
)

var testConfig = Config{
	SSID: "TestNet", Password: "password123", Tag: TagWiFi, Mode: ModeBoth,
	IPs: []netip.Addr{netip.MustParseAddr("192.168.1.91")}, Duration: 200 * time.Millisecond, Interval: time.Millisecond,
}

func TestPlan(t *testing.T) {
	for mode, n := range map[Mode]int{ModeV1: 2, ModeV2: 2, ModeBoth: 4} {
		cfg := testConfig
		cfg.Mode = mode
		p, err := NewPlan(cfg)
		if err != nil || len(p.Sequences) != n || p.Custom != "1.91(AP)&0" {
			t.Errorf("%s: %+v, %v", mode, p, err)
		}
	}
	cfg := testConfig
	cfg.Mode = "v3"
	if _, err := NewPlan(cfg); err == nil {
		t.Error("unknown mode was accepted")
	}
}

// fakeAir stands in for the radio: after a few datagrams the speaker answers.
type fakeAir struct {
	sent  atomic.Int32
	after int32
	reply func()
}

func (f *fakeAir) WriteTo(p []byte, _ net.Addr) (int, error) {
	if f.sent.Add(1) == f.after {
		f.reply()
	}
	return len(p), nil
}

func runConnect(t *testing.T, ctx context.Context, after int32) (speaker.Report, error) {
	t.Helper()
	reports, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer reports.Close()
	air := &fakeAir{after: after, reply: func() {
		c, err := net.Dial("udp4", reports.LocalAddr().String())
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		fmt.Fprint(c, "unrelated")
		fmt.Fprint(c, "Sonica/1 REPORT ADDRESS TO OREMOTE: 192.168.1.50:9364 00-22-DE-00-00-01 BROADCASTTYPE:0")
	}}
	plan, err := NewPlan(testConfig)
	if err != nil {
		t.Fatal(err)
	}
	return connect(ctx, testConfig, plan, []elian.PacketWriter{air}, reports, 50*time.Millisecond, func(Event) {})
}

func TestConnect(t *testing.T) {
	if r, err := runConnect(t, t.Context(), 20); err != nil || r.Name != "Sonica/1" {
		t.Errorf("got %+v, %v", r, err)
	}
	if _, err := runConnect(t, t.Context(), -1); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("silent speaker: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := runConnect(t, ctx, -1); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}

func TestWaitRestart(t *testing.T) {
	for name, tc := range map[string]struct {
		states []bool // the last one repeats
		ok     bool
	}{
		"restarts":         {[]bool{true, true, false, false, true}, true},
		"never goes down":  {[]bool{true}, false},
		"never comes back": {[]bool{true, false}, false},
	} {
		i := -1
		alive := func() bool { i = min(i+1, len(tc.states)-1); return tc.states[i] }
		err := waitRestart(t.Context(), alive, time.Millisecond, 30*time.Millisecond, 30*time.Millisecond)
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFinish(t *testing.T) {
	var commands []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		command, connectID, _ := strings.Cut(r.URL.Path, "_")
		commands = append(commands, command)
		query, _ := url.QueryUnescape(r.URL.RawQuery)
		var m map[string]any
		if err := json.Unmarshal([]byte(query), &m); err != nil {
			t.Errorf("%s: bad JSON %q", command, query)
		}
		if m["connectId"] != connectID {
			t.Errorf("%s: connectId %v, path suffix %q", command, m["connectId"], connectID)
		}
		if m["speakerGroupEventType"] == "addMultiSpeaker" {
			go func() {
				resp, err := http.Get("http://" + connectID + "/sendPushMsg?" +
					url.QueryEscape(`{"msgType":1205,"groupList":[{"speakerGroupName":"Sonica/1"}]}`))
				if err != nil {
					t.Error(err)
					return
				}
				resp.Body.Close()
			}()
		}
		fmt.Fprint(w, `{"success":true}`)
	}))
	defer srv.Close()
	cb, err := speaker.ListenCallbacks([]uint16{0})
	if err != nil {
		t.Fatal(err)
	}
	defer cb.Close()
	addr := netip.MustParseAddrPort(srv.Listener.Addr().String())
	groups, err := finish(t.Context(), speaker.NewClient(addr, netip.MustParseAddr("127.0.0.1"), cb.Port()), cb)
	if err != nil || len(groups) != 1 || groups[0].Name != "Sonica/1" {
		t.Errorf("got %+v, %v", groups, err)
	}
	if got := strings.Join(commands, " "); got != "/apptimeeventcommand /loginspeaker /speakergroupeventcommand" {
		t.Errorf("commands: %s", got)
	}
}

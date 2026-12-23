package speaker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRenameAndVerify(t *testing.T) {
	cb, err := ListenCallbacks([]uint16{0})
	if err != nil {
		t.Fatal(err)
	}
	defer cb.Close()
	var mu sync.Mutex
	name, next, stale := "Old/1", "", 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query, _ := url.QueryUnescape(r.URL.RawQuery)
		var m map[string]any
		json.Unmarshal([]byte(query), &m)
		mu.Lock()
		defer mu.Unlock()
		push := `{"msgType":1221}`
		if m["speakerGroupEventType"] == "changeSpeakerGroupName" {
			next = m["baseGroupNewName"].(string)
		} else {
			if next != "" {
				if stale--; stale < 0 {
					name = next
				}
			}
			push = fmt.Sprintf(`{"msgType":1205,"groupList":[{"speakerGroupName":%q,"speakerList":[{"speakerName":%q,"speakerIp":"127.0.0.1"}]}]}`, name, name)
		}
		go http.Get(fmt.Sprintf("http://127.0.0.1:%d/?%s", cb.Port(), url.QueryEscape(push)))
		io.WriteString(w, `{"success":true}`)
	}))
	defer srv.Close()
	ip := netip.MustParseAddr("127.0.0.1")
	s := &Session{Client: NewClient(netip.MustParseAddrPort(srv.Listener.Addr().String()), ip, cb.Port()), Callbacks: cb, IP: ip}
	if err := s.Resolve(t.Context()); err != nil || s.Target.Name != "Old/1" {
		t.Fatalf("got %+v, %v", s.Target, err)
	}
	if err := s.RenameAndVerify(t.Context(), "New"); err != nil || !strings.HasPrefix(s.Target.Name, "New/") {
		t.Errorf("got %+v, %v", s.Target, err)
	}
}

func TestVolume(t *testing.T) {
	p := Push{MsgVolumeList, []byte(`{"speakerVolumeList":[{"speakerMac":"A","speakerVolume":10},{"speakerMac":"B","speakerVolume":38.0}]}`)}
	if v, ok := p.Volume("B"); !ok || v != 38 {
		t.Errorf("got %d, %v", v, ok)
	}
	if _, ok := p.Volume("C"); ok {
		t.Error("found a speaker that is not in the list")
	}
}

func TestPasswordIsNotLogged(t *testing.T) {
	c := NewClient(netip.MustParseAddrPort("127.0.0.1:1"), netip.MustParseAddr("127.0.0.1"), 1)
	var log string
	c.Log = func(s string) { log = s }
	c.JoinWiFi(t.Context(), "Net", "s3cret") // fails to connect, which is fine
	if !strings.Contains(log, "Net") || strings.Contains(log, "s3cret") {
		t.Errorf("logged %q", log)
	}
}

func TestCallbacksAcceptLooseHTTP(t *testing.T) {
	js := `{"msgType":1205,"groupList":[{"speakerGroupName":"Living room + 50%/1"}]}`
	for name, request := range map[string]string{
		"encoded query":      "GET /sendPushMsg?" + url.QueryEscape(js) + " HTTP/1.1\r\nHost: x\r\n\r\n",
		"raw query, no host": "GET /sendPushMsg?" + js + " HTTP/1.1\r\n\r\n",
		"body":               fmt.Sprintf("POST /sendPushMsg HTTP/1.1\r\ncontent-length: %d\r\n\r\n%s", len(js), js),
		"string type":        "GET /sendPushMsg?" + url.QueryEscape(`{"msgType":"1205","groupList":[{"speakerGroupName":"Living room + 50%/1"}]}`) + " HTTP/1.1\r\n\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			cb, err := ListenCallbacks([]uint16{0})
			if err != nil {
				t.Fatal(err)
			}
			defer cb.Close()
			conn, err := net.Dial("tcp4", fmt.Sprintf("127.0.0.1:%d", cb.Port()))
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			io.WriteString(conn, request)
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			p, err := cb.WaitFor(ctx, 0, MsgGroupList)
			if err != nil {
				t.Fatal(err)
			}
			groups, err := p.Groups()
			if err != nil || len(groups) != 1 || groups[0].Name != "Living room + 50%/1" {
				t.Errorf("got %+v, %v", groups, err)
			}
		})
	}
}

func TestParseReport(t *testing.T) {
	r, ok := ParseReport("My Sonica/1700000000000 REPORT ADDRESS TO OREMOTE: 192.168.1.50:9364 00-22-DE-00-00-01 BROADCASTTYPE:0\x00")
	want := Report{"My Sonica/1700000000000", netip.MustParseAddr("192.168.1.50"), "00-22-DE-00-00-01"}
	if !ok || r != want {
		t.Errorf("got %+v, %v", r, ok)
	}
	for _, s := range []string{"", "NOTIFY OREMOTE LOGIN", "x REPORT ADDRESS TO OREMOTE:", "x REPORT ADDRESS TO OREMOTE: junk"} {
		if _, ok := ParseReport(s); ok {
			t.Errorf("%q was accepted", s)
		}
	}
}

// TestLive reads the group list of a real speaker without changing its
// settings: SONICA_SPEAKER=192.168.1.50 go test -run Live -v ./internal/speaker
func TestLive(t *testing.T) {
	env := os.Getenv("SONICA_SPEAKER")
	if env == "" {
		t.Skip("SONICA_SPEAKER is not set")
	}
	ip := netip.MustParseAddr(env)
	local, err := LocalIP(ip)
	if err != nil {
		t.Fatal(err)
	}
	cb, err := ListenCallbacks(CallbackPorts)
	if err != nil {
		t.Fatal(err)
	}
	defer cb.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	c := NewClient(netip.AddrPortFrom(ip, ControlPort), local, cb.Port())
	if err := c.Login(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	mark := cb.Mark()
	if err := c.RequestGroups(ctx); err != nil {
		t.Fatal(err)
	}
	p, err := cb.WaitFor(ctx, mark, MsgGroupList)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := p.Groups()
	if err != nil || len(groups) == 0 {
		t.Fatalf("got %+v, %v", groups, err)
	}
	t.Logf("%+v", groups)
}

// Package speaker talks to a configured speaker over HTTP.
//
// Commands are GET requests whose query is URL-encoded JSON. The synchronous
// reply only acknowledges the command; data arrives later as an HTTP request
// from the speaker to one of our callback ports.
package speaker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime"
	"strings"
	"time"
)

// ControlPort is the speaker's port for everything except volume and mute.
const ControlPort = 9364

// AppID identifies this client in the speaker's app registry. The registry can
// only grow, so the value is the same for all installations and must not change.
const AppID = "e4a8ac58-4848-5ae2-9d53-c529aa808ee2"

// volumePort serves /soundeventcommand.
const volumePort = 9500

// Client sends commands to one speaker.
type Client struct {
	// Log, if set, receives a line for every command. Passwords are masked.
	Log func(string)

	control   string // http://ip:port
	volume    string
	localIP   netip.Addr
	connectID string // where the speaker sends its data
	http      *http.Client
}

// NewClient returns a client for the speaker at addr. The callbacks must be
// listening on callbackPort of localIP.
func NewClient(addr netip.AddrPort, localIP netip.Addr, callbackPort uint16) *Client {
	return &Client{
		control:   "http://" + addr.String(),
		volume:    "http://" + netip.AddrPortFrom(addr.Addr(), volumePort).String(),
		localIP:   localIP,
		connectID: netip.AddrPortFrom(localIP, callbackPort).String(),
		// The speaker is on the LAN: never go through a configured proxy.
		http: &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}},
	}
}

// LocalIP returns the address this computer uses to reach the speaker.
func LocalIP(speaker netip.Addr) (netip.Addr, error) {
	conn, err := net.Dial("udp4", netip.AddrPortFrom(speaker, ControlPort).String())
	if err != nil {
		return netip.Addr{}, err
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap(), nil
}

// Send issues a command such as "/setupcommand". connectId and msgId are added
// to params. A nil error means the speaker accepted the command, not that it
// has carried it out.
func (c *Client) Send(ctx context.Context, command string, params map[string]any) error {
	return c.send(ctx, command, "_"+c.connectID, c.connectID, params)
}

// sendSoftAP issues a command of the app's SoftAP scenario. These have no path
// suffix and are answered on a separate port.
func (c *Client) sendSoftAP(ctx context.Context, command string, params map[string]any) error {
	return c.send(ctx, command, "", netip.AddrPortFrom(c.localIP, softAPPort).String(), params)
}

func (c *Client) send(ctx context.Context, command, suffix, connectID string, params map[string]any) error {
	data := map[string]any{
		"connectId": connectID,
		"msgId":     fmt.Sprintf("%s_%d", AppID, time.Now().UnixMilli()),
	}
	maps.Copy(data, params)
	js, err := encode(data)
	if err != nil {
		return err
	}
	if c.Log != nil {
		shown := js
		if _, ok := data["password"]; ok {
			masked := maps.Clone(data)
			masked["password"] = "***"
			shown, _ = encode(masked)
		}
		c.Log(command + " " + shown)
	}
	return c.get(ctx, command, suffix+"?"+url.QueryEscape(js))
}

func encode(v any) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return strings.TrimSpace(b.String()), err
}

func (c *Client) get(ctx context.Context, command, rest string) error {
	base := c.control
	if command == "/soundeventcommand" {
		base = c.volume
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+command+rest, nil)
	if err != nil {
		return fmt.Errorf("invalid command %q", command)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ue, ok := err.(*url.Error); ok {
			err = ue.Err // drop the long encoded URL from the message
		}
		return fmt.Errorf("%s: %w", command, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%s: %w", command, err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", command, resp.StatusCode)
	}
	var reply struct {
		Success *bool `json:"success"`
	}
	if json.Unmarshal(body, &reply) == nil && reply.Success != nil && !*reply.Success {
		return fmt.Errorf("%s: rejected by the speaker", command)
	}
	return nil
}

// Login sets the speaker's clock and registers this client.
func (c *Client) Login(ctx context.Context) error {
	now := time.Now()
	err := c.Send(ctx, "/apptimeeventcommand", map[string]any{
		"year": now.Year(), "month": int(now.Month()), "day": now.Day(),
		"hour": now.Hour(), "minute": now.Minute(), "second": now.Second(),
		"timeZone": "GMT" + now.Format("-07:00"),
	})
	if err != nil {
		return err
	}
	device := "PC"
	if runtime.GOOS == "darwin" {
		device = "Mac"
	}
	return c.Send(ctx, "/loginspeaker", map[string]any{"appId": AppID, "deviceName": device})
}

// FinishSetup is the step the original app performs after Elian. Until then the
// speaker accepts commands but never sends any data back.
func (c *Client) FinishSetup(ctx context.Context) error {
	return c.Send(ctx, "/speakergroupeventcommand", map[string]any{
		"speakerGroupEventType": "addMultiSpeaker",
		"addSpeakerCount":       0,
		"addSpeakerList":        []any{},
		"soundEffect":           1,
	})
}

// RequestGroups asks for a MsgGroupList push.
func (c *Client) RequestGroups(ctx context.Context) error {
	return c.Send(ctx, "/speakergroupeventcommand", map[string]any{"speakerGroupEventType": "getGroupList"})
}

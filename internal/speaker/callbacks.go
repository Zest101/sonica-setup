package speaker

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CallbackPorts are the ports the speaker connects to. The first one is the
// primary: it is announced in connectId.
var CallbackPorts = []uint16{14361, 24361, 34361, 44361, 54361, softAPPort}

// softAPPort receives the replies to commands of the app's SoftAP scenario.
const softAPPort = 4361

const maxPushSize = 4 << 20

// Push is a message sent by the speaker.
type Push struct {
	Type int
	Data json.RawMessage
}

// Group is an entry of MsgGroupList.
type Group struct {
	Name     string `json:"speakerGroupName"`
	Speakers []struct {
		Name string `json:"speakerName"`
		IP   string `json:"speakerIp"`
		MAC  string `json:"speakerMac"`
	} `json:"speakerList"`
}

// Groups decodes a MsgGroupList message.
func (p Push) Groups() ([]Group, error) {
	var m struct {
		Groups []Group `json:"groupList"`
	}
	err := json.Unmarshal(p.Data, &m)
	return m.Groups, err
}

// Volume returns the volume of one speaker from a MsgVolumeList message.
func (p Push) Volume(mac string) (int, bool) {
	var m struct {
		List []struct {
			MAC    string  `json:"speakerMac"`
			Volume float64 `json:"speakerVolume"`
		} `json:"speakerVolumeList"`
	}
	if json.Unmarshal(p.Data, &m) != nil {
		return 0, false
	}
	for _, s := range m.List {
		if s.MAC == mac {
			return int(s.Volume), true
		}
	}
	return 0, false
}

// SSID returns the network name from a MsgAbout message; it is empty for a
// cable connection.
func (p Push) SSID() string {
	var m struct {
		Network struct {
			SSID string `json:"ssid"`
		} `json:"networkInfo"`
	}
	json.Unmarshal(p.Data, &m)
	return m.Network.SSID
}

// Callbacks receives push messages.
type Callbacks struct {
	// Failed holds the errors of secondary ports that could not be opened.
	Failed []error

	listeners []net.Listener
	mu        sync.Mutex
	pushes    []Push
	changed   chan struct{} // closed and replaced on every new push
}

// ListenCallbacks opens the ports. Only a failure on the primary one is fatal.
func ListenCallbacks(ports []uint16) (*Callbacks, error) {
	cb := &Callbacks{changed: make(chan struct{})}
	for i, port := range ports {
		l, err := net.Listen("tcp4", fmt.Sprintf(":%d", port))
		if err != nil {
			if i == 0 {
				return nil, fmt.Errorf("callback port: %w", err)
			}
			cb.Failed = append(cb.Failed, err)
			continue
		}
		cb.listeners = append(cb.listeners, l)
		go cb.serve(l)
	}
	return cb, nil
}

// Port returns the primary port.
func (cb *Callbacks) Port() uint16 {
	return uint16(cb.listeners[0].Addr().(*net.TCPAddr).Port)
}

// Close stops listening.
func (cb *Callbacks) Close() {
	for _, l := range cb.listeners {
		l.Close()
	}
}

// Mark returns a position for WaitFor: messages before it are ignored.
func (cb *Callbacks) Mark() int {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return len(cb.pushes)
}

// Next returns the message at position mark, waiting for it if necessary.
func (cb *Callbacks) Next(ctx context.Context, mark int) (Push, error) {
	for {
		cb.mu.Lock()
		pushes, changed := cb.pushes, cb.changed
		cb.mu.Unlock()
		if mark < len(pushes) {
			return pushes[mark], nil
		}
		select {
		case <-ctx.Done():
			return Push{}, ctx.Err()
		case <-changed:
		}
	}
}

// WaitFor returns the first message of one of the types received after mark.
func (cb *Callbacks) WaitFor(ctx context.Context, mark int, types ...int) (Push, error) {
	for ; ; mark++ {
		p, err := cb.Next(ctx, mark)
		if err != nil || slices.Contains(types, p.Type) {
			return p, err
		}
	}
}

func (cb *Callbacks) serve(l net.Listener) {
	for {
		conn, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		go cb.handle(conn)
	}
}

// handle reads one request. net/http is deliberately not used: it answers 400
// to requests that are not strictly valid (for example without a Host header),
// and the firmware's HTTP client is not under our control.
func (cb *Callbacks) handle(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(io.LimitReader(conn, maxPushSize))
	line, err := r.ReadString('\n')
	if err != nil {
		return
	}
	length := 0
	for {
		h, err := r.ReadString('\n')
		if err != nil {
			return
		}
		h = strings.TrimSpace(h)
		if h == "" {
			break
		}
		if k, v, _ := strings.Cut(h, ":"); strings.EqualFold(k, "Content-Length") {
			length, _ = strconv.Atoi(strings.TrimSpace(v))
		}
	}
	var body []byte
	if length > 0 && length <= maxPushSize {
		body = make([]byte, length)
		if _, err := io.ReadFull(r, body); err != nil {
			return
		}
	}
	io.WriteString(conn, "HTTP/1.0 200 OK\r\nContent-Length: 0\r\n\r\n")

	// "GET <target> HTTP/1.1"; the target itself may contain spaces.
	_, target, _ := strings.Cut(strings.TrimSpace(line), " ")
	if i := strings.LastIndex(target, " HTTP/"); i >= 0 {
		target = target[:i]
	}
	_, query, _ := strings.Cut(target, "?")
	for _, raw := range []string{query, string(body)} {
		if p, ok := parsePush(raw); ok {
			cb.mu.Lock()
			cb.pushes = append(cb.pushes, p)
			close(cb.changed)
			cb.changed = make(chan struct{})
			cb.mu.Unlock()
			return
		}
	}
}

// parsePush accepts JSON either URL-encoded or as is.
func parsePush(raw string) (Push, bool) {
	candidates := []string{raw}
	if s, err := url.QueryUnescape(raw); err == nil {
		candidates = []string{s, raw}
	}
	for _, s := range candidates {
		i := strings.IndexByte(s, '{')
		if i < 0 {
			continue
		}
		var m struct {
			Type any `json:"msgType"` // number or string
		}
		data := []byte(s[i:])
		if json.Unmarshal(data, &m) != nil || m.Type == nil {
			continue
		}
		if n, err := strconv.Atoi(fmt.Sprint(m.Type)); err == nil {
			return Push{n, data}, true
		}
	}
	return Push{}, false
}

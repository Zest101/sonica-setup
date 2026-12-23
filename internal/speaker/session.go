package speaker

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"
)

// ErrNoData means the speaker accepted a command but the data never came.
var ErrNoData = errors.New("the speaker accepted the command but sent no data")

// Session is a logged-in connection to one speaker.
type Session struct {
	*Client
	Callbacks *Callbacks
	IP        netip.Addr
	Target    Target // filled in by Resolve
}

// Open starts listening for the speaker's messages. Call Login next.
func Open(ip netip.Addr) (*Session, error) {
	local, err := LocalIP(ip)
	if err != nil {
		return nil, err
	}
	cb, err := ListenCallbacks(CallbackPorts)
	if err != nil {
		return nil, fmt.Errorf("%w (is another copy running?)", err)
	}
	return &Session{Client: NewClient(netip.AddrPortFrom(ip, ControlPort), local, cb.Port()), Callbacks: cb, IP: ip}, nil
}

// Close stops listening.
func (s *Session) Close() { s.Callbacks.Close() }

// Ask sends a command and waits for the message that answers it.
func (s *Session) Ask(ctx context.Context, wait time.Duration, send func(context.Context) error, types ...int) (Push, error) {
	mark := s.Callbacks.Mark()
	if err := send(ctx); err != nil {
		return Push{}, err
	}
	waitCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	p, err := s.Callbacks.WaitFor(waitCtx, mark, types...)
	if err != nil && ctx.Err() == nil {
		return p, fmt.Errorf("%w within %s", ErrNoData, wait)
	}
	return p, err
}

// Resolve asks the speaker for its names and stores them in Target.
func (s *Session) Resolve(ctx context.Context) error {
	p, err := s.Ask(ctx, 8*time.Second, s.RequestGroups, MsgGroupList)
	if err != nil {
		return err
	}
	groups, err := p.Groups()
	if err != nil {
		return err
	}
	for _, g := range groups {
		for _, sp := range g.Speakers {
			if sp.IP == s.IP.String() {
				s.Target = Target{Name: sp.Name, MAC: sp.MAC, Group: g.Name}
				return nil
			}
		}
	}
	return fmt.Errorf("%s is missing from its own group list; restarting the speaker may help", s.IP)
}

// CleanName trims a visible name and checks that it can be used. The slash
// separates the name from the timestamp the speaker keeps with it.
func CleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, "/") {
		return "", errors.New("the speaker name must not be empty or contain \"/\"")
	}
	return name, nil
}

// RenameAndVerify changes the visible name and waits until the speaker reports
// it. No particular message confirms a rename, so the name is read back.
func (s *Session) RenameAndVerify(ctx context.Context, name string) error {
	full, err := s.Rename(ctx, s.Target, name)
	if err != nil {
		return err
	}
	for range 10 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(400 * time.Millisecond):
		}
		if err := s.Resolve(ctx); err != nil {
			return err
		}
		if s.Target.Name == full {
			return nil
		}
	}
	return fmt.Errorf("the speaker is still called %s", s.Target.Name)
}

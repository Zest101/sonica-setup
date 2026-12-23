// Package setup runs the first-time setup scenario: broadcast the credentials
// with Elian, wait for the speaker to announce itself, then finish the setup.
// It prints nothing; progress is reported as events, for a CLI or a GUI alike.
package setup

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/Zest101/sonica-setup/internal/elian"
	"github.com/Zest101/sonica-setup/internal/speaker"
)

const (
	gracePeriod  = 30 * time.Second // keep listening after the last datagram
	settleDelay  = 3 * time.Second  // between the announcement and the commands
	loginDelay   = time.Second
	replyTimeout = 8 * time.Second
)

// ErrNoAnswer means no speaker announced itself in time.
var ErrNoAnswer = errors.New("the speaker did not answer")

// Mode selects the Elian protocol versions to send.
type Mode string

const (
	ModeV1   Mode = "v1"
	ModeV2   Mode = "v2"
	ModeBoth Mode = "both"
)

// Tags tell the speaker how it is being connected; a trailing "&1" instead of
// "&0" means a Sonica DAC.
const (
	TagWiFi  = "(AP)&0"
	TagWired = "(WD)&0"
)

// Config describes one setup attempt.
type Config struct {
	SSID     string
	Password string
	Tag      string       // TagWiFi, TagWired or a custom one
	IPs      []netip.Addr // local addresses of the interfaces to send from
	Mode     Mode
	Duration time.Duration
	Interval time.Duration
}

// Plan is what will be transmitted.
type Plan struct {
	Custom    string
	V1, V2    []byte // nil if the version is not used
	Sequences [][]elian.Datagram
}

// NewPlan builds the packets without sending anything.
func NewPlan(cfg Config) (Plan, error) {
	if len(cfg.IPs) == 0 {
		return Plan{}, errors.New("no local address to send from")
	}
	ip := cfg.IPs[0]
	if !ip.Is4() {
		return Plan{}, fmt.Errorf("%s is not an IPv4 address", ip)
	}
	o := ip.As4()
	p := Plan{Custom: fmt.Sprintf("%d.%d%s", o[2], o[3], cfg.Tag)}
	cred := elian.Credentials{SSID: cfg.SSID, Password: cfg.Password, Custom: p.Custom}
	switch cfg.Mode {
	case ModeV1, ModeV2, ModeBoth:
	default:
		return Plan{}, fmt.Errorf("unknown mode %q", cfg.Mode)
	}
	var err error
	if cfg.Mode != ModeV2 {
		if p.V1, err = elian.PacketV1(cred); err != nil {
			return Plan{}, err
		}
		p.Sequences = append(p.Sequences, elian.SequencesV1(p.V1)...)
	}
	if cfg.Mode != ModeV1 {
		if p.V2, err = elian.PacketV2(cred); err != nil {
			return Plan{}, err
		}
		p.Sequences = append(p.Sequences, elian.SequencesV2(p.V2)...)
	}
	return p, nil
}

// Event is one of Sending, Listening.
type Event interface{ event() }

// Sending is reported about once a second during the transmission.
type Sending struct {
	elian.Progress
	Remaining time.Duration
}

// Listening is reported when sending is over but an answer may still come.
type Listening struct{ For time.Duration }

func (Sending) event()   {}
func (Listening) event() {}

// Connect broadcasts the credentials until a speaker announces itself.
func Connect(ctx context.Context, cfg Config, on func(Event)) (speaker.Report, error) {
	plan, err := NewPlan(cfg)
	if err != nil {
		return speaker.Report{}, err
	}
	// Listen first, so that a quick answer is not missed.
	reports, err := speaker.ListenReports()
	if err != nil {
		return speaker.Report{}, err
	}
	defer reports.Close()
	var conns []elian.PacketWriter
	for _, ip := range cfg.IPs {
		c, err := elian.Open(ip)
		if err != nil {
			return speaker.Report{}, err
		}
		defer c.Close()
		conns = append(conns, c)
	}
	return connect(ctx, cfg, plan, conns, reports, gracePeriod, on)
}

func connect(ctx context.Context, cfg Config, plan Plan, conns []elian.PacketWriter, reports net.PacketConn, grace time.Duration, on func(Event)) (speaker.Report, error) {
	found := make(chan speaker.Report, 1)
	go func() {
		if r, err := speaker.ReadReport(reports); err == nil {
			found <- r
		}
	}()

	end := time.Now().Add(cfg.Duration)
	sendCtx, stop := context.WithDeadline(ctx, end)
	defer stop()
	sendErr := make(chan error, 1)
	go func() {
		sendErr <- elian.Broadcast(sendCtx, conns, plan.Sequences, cfg.Interval, func(p elian.Progress) {
			on(Sending{p, max(0, time.Until(end))})
		})
	}()

	select {
	case r := <-found:
		stop()
		<-sendErr // no events after returning
		return r, nil
	case err := <-sendErr:
		if err != nil {
			return speaker.Report{}, err
		}
	}
	if ctx.Err() != nil {
		return speaker.Report{}, ctx.Err()
	}
	on(Listening{grace})
	select {
	case r := <-found:
		return r, nil
	case <-ctx.Done():
		return speaker.Report{}, ctx.Err()
	case <-time.After(grace):
		return speaker.Report{}, ErrNoAnswer
	}
}

// Settle waits until a speaker that has just announced itself is ready.
func Settle(ctx context.Context) error { return sleep(ctx, settleDelay) }

// Finish completes the setup of a connected speaker and returns its groups as
// confirmation that it now sends data.
func Finish(ctx context.Context, ip netip.Addr) ([]speaker.Group, error) {
	local, err := speaker.LocalIP(ip)
	if err != nil {
		return nil, err
	}
	cb, err := speaker.ListenCallbacks(speaker.CallbackPorts)
	if err != nil {
		return nil, err
	}
	defer cb.Close()
	return finish(ctx, speaker.NewClient(netip.AddrPortFrom(ip, speaker.ControlPort), local, cb.Port()), cb)
}

func finish(ctx context.Context, c *speaker.Client, cb *speaker.Callbacks) ([]speaker.Group, error) {
	if err := c.Login(ctx); err != nil {
		return nil, err
	}
	if err := sleep(ctx, loginDelay); err != nil {
		return nil, err
	}
	mark := cb.Mark()
	if err := c.FinishSetup(ctx); err != nil {
		return nil, err
	}
	waitCtx, cancel := context.WithTimeout(ctx, replyTimeout)
	defer cancel()
	push, err := cb.WaitFor(waitCtx, mark, speaker.MsgGroupList)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("the speaker accepted the command but sent no data back")
	}
	return push.Groups()
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

package main

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/Zest101/sonica-setup/internal/elian"
	"github.com/Zest101/sonica-setup/internal/netinfo"
	"github.com/Zest101/sonica-setup/internal/setup"
	"github.com/Zest101/sonica-setup/internal/speaker"
)

// App is the part of the wizard the page can call.
type App struct {
	ctx context.Context

	mu     sync.Mutex
	cancel context.CancelFunc // non-nil while an operation is running
}

func (a *App) start(ctx context.Context) { a.ctx = ctx }

// begin allows one operation at a time: they all use the same network ports.
func (a *App) begin() (context.Context, func(), error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		return nil, nil, errors.New("another operation is still running")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.cancel = cancel
	return ctx, func() {
		cancel()
		a.mu.Lock()
		a.cancel = nil
		a.mu.Unlock()
	}, nil
}

// Cancel stops the running operation, if any.
func (a *App) Cancel() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
	}
}

// Network tells the page whether setup can work from this computer.
type Network struct {
	Status    string    `json:"status"` // ok, blocked, offline or unknown
	PHYMode   string    `json:"phyMode"`
	Channel   string    `json:"channel"`
	IP        string    `json:"ip"`
	Addresses []Address `json:"addresses"` // to choose from if the status is unknown
	Saved     []string  `json:"saved"`     // names to suggest; may be empty
}

// Address is a local address the user can choose.
type Address struct {
	Interface string `json:"interface"`
	IP        string `json:"ip"`
}

// CheckNetwork inspects the current Wi-Fi connection.
func (a *App) CheckNetwork() Network {
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	w, err := netinfo.CurrentWiFi(ctx)
	n := Network{PHYMode: w.PHYMode, Channel: w.Channel}
	switch {
	case errors.Is(err, netinfo.ErrUnsupported):
		n.Status = "unknown"
		for _, x := range netinfo.Addresses() {
			n.Addresses = append(n.Addresses, Address{x.Interface, x.IP.String()})
		}
	case err != nil || !w.IP.IsValid():
		n.Status = "offline"
	case w.BlocksElian():
		n.Status, n.IP = "blocked", w.IP.String()
	default:
		n.Status, n.IP = "ok", w.IP.String()
	}
	if w.Interface != "" {
		n.Saved, _ = netinfo.SavedNetworks(ctx, w.Interface) // only a convenience
	}
	return n
}

// Request is what the user entered.
type Request struct {
	IP       string `json:"ip"`
	SSID     string `json:"ssid"`
	Password string `json:"password"`
	Wired    bool   `json:"wired"`
	Name     string `json:"name"` // empty: keep the current one
}

func (r Request) config() (setup.Config, error) {
	ip, err := netip.ParseAddr(r.IP)
	if err != nil {
		return setup.Config{}, errors.New("this computer has no usable network address")
	}
	cfg := setup.Config{
		SSID: r.SSID, Password: r.Password, Tag: setup.TagWiFi, IPs: []netip.Addr{ip},
		Mode: setup.ModeBoth, Duration: 3 * time.Minute, Interval: 10 * time.Millisecond,
	}
	if r.Wired {
		cfg.SSID, cfg.Password, cfg.Tag = " ", " ", setup.TagWired
		return cfg, nil
	}
	if n := len(r.Password); n > 0 && (n < 8 || n > 63) {
		return cfg, errors.New("a Wi-Fi password has 8 to 63 characters")
	}
	_, err = setup.NewPlan(cfg) // checks the lengths
	return cfg, err
}

// Outcome is the result of an operation. Code selects the advice to show.
type Outcome struct {
	Code    string `json:"code"` // ok, canceled, invalid, no-answer, cannot-send, unfinished or error
	Message string `json:"message"`
	Name    string `json:"name"`
	IP      string `json:"ip"`
	Warning string `json:"warning"`
	Rang    bool   `json:"rang"`
	// RenameFailed offers the user another attempt.
	RenameFailed bool `json:"renameFailed"`
}

func failure(code string, err error) Outcome {
	switch {
	case errors.Is(err, context.Canceled):
		code = "canceled"
	case errors.Is(err, setup.ErrNoAnswer):
		code = "no-answer"
	case errors.Is(err, elian.ErrCannotSend):
		code = "cannot-send"
	}
	return Outcome{Code: code, Message: err.Error()}
}

// Setup runs the whole scenario. Progress goes to the page as events.
func (a *App) Setup(r Request) Outcome {
	cfg, err := r.config()
	if err == nil && r.Name != "" {
		r.Name, err = speaker.CleanName(r.Name)
	}
	if err != nil {
		return failure("invalid", err)
	}
	ctx, done, err := a.begin()
	if err != nil {
		return failure("error", err)
	}
	defer done()
	found, err := setup.Connect(ctx, cfg, a.emit)
	if err != nil {
		return failure("error", err)
	}
	return a.complete(ctx, found.IP, r.Name)
}

// Resume repeats the steps after the speaker has joined the network.
func (a *App) Resume(ip, name string) Outcome {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return failure("error", err)
	}
	ctx, done, err := a.begin()
	if err != nil {
		return failure("error", err)
	}
	defer done()
	return a.complete(ctx, addr, strings.TrimSpace(name))
}

func (a *App) complete(ctx context.Context, ip netip.Addr, name string) Outcome {
	res, err := setup.Complete(ctx, ip, name, a.emit)
	if err != nil {
		o := failure("unfinished", err)
		o.IP = ip.String()
		return o
	}
	o := Outcome{Code: "ok", Name: visibleName(res.Target.Name), IP: ip.String(), Rang: res.Rang, RenameFailed: res.RenameErr != nil}
	if res.RestartErr != nil {
		o.Warning = res.RestartErr.Error()
	}
	return o
}

func (a *App) emit(e setup.Event) {
	switch e := e.(type) {
	case setup.Sending:
		runtime.EventsEmit(a.ctx, "progress", "sending", int(e.Remaining.Seconds()))
	case setup.Listening:
		runtime.EventsEmit(a.ctx, "progress", "listening", int(e.For.Seconds()))
	case setup.Stage:
		runtime.EventsEmit(a.ctx, "progress", string(e), 0)
	}
}

// Ring plays a sound on the speaker.
func (a *App) Ring(ip string) error {
	return a.with(ip, func(ctx context.Context, s *speaker.Session) error { return s.Ring(ctx) })
}

// Rename changes the visible name and returns the one the speaker reports.
func (a *App) Rename(ip, name string) (string, error) {
	name, err := speaker.CleanName(name)
	if err != nil {
		return "", err
	}
	var now string
	err = a.with(ip, func(ctx context.Context, s *speaker.Session) error {
		if err := s.Resolve(ctx); err != nil {
			return err
		}
		err := s.RenameAndVerify(ctx, name)
		now = visibleName(s.Target.Name)
		return err
	})
	return now, err
}

func (a *App) with(ip string, do func(context.Context, *speaker.Session) error) error {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return err
	}
	ctx, done, err := a.begin()
	if err != nil {
		return err
	}
	defer done()
	s, err := speaker.Open(addr)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Login(ctx); err != nil {
		return err
	}
	return do(ctx, s)
}

// visibleName drops the timestamp from "<name>/<timestamp>".
func visibleName(full string) string {
	name, _, _ := strings.Cut(full, "/")
	return name
}

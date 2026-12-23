package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Zest101/sonica-setup/internal/discover"
	"github.com/Zest101/sonica-setup/internal/speaker"
)

// options are common to all commands that talk to a configured speaker.
type options struct {
	speaker      string
	wait         time.Duration
	verbose      bool
	showPassword bool
	yes          bool
}

func (o *options) register(fs *flag.FlagSet) {
	fs.StringVar(&o.speaker, "speaker", os.Getenv("SONICA_SPEAKER"),
		"IP `address` of the speaker (default: $SONICA_SPEAKER, otherwise found automatically)")
	fs.DurationVar(&o.wait, "wait", 0, "how long to wait for data (default depends on the command)")
	fs.BoolVar(&o.verbose, "v", false, "show commands and all messages from the speaker")
}

func (o *options) waitOr(d time.Duration) time.Duration {
	if o.wait > 0 {
		return o.wait
	}
	return d
}

// session is a speaker session with the command-line options.
type session struct {
	*speaker.Session
	opts options
}

// openSession finds the speaker and logs in. With needTarget it also asks for
// the speaker's names, which many commands must contain.
func openSession(ctx context.Context, o options, needTarget bool) (*session, error) {
	ip, err := findSpeaker(ctx, o.speaker)
	if err != nil {
		return nil, err
	}
	inner, err := speaker.Open(ip)
	if err != nil {
		return nil, err
	}
	for _, err := range inner.Callbacks.Failed {
		fmt.Fprintf(os.Stderr, "Warning: %v; some answers may be lost\n", err)
	}
	s := &session{inner, o}
	if o.verbose {
		s.Log = func(line string) { fmt.Fprintln(os.Stderr, ">>>", line) }
		go s.trace()
	}
	err = s.Login(ctx)
	if err == nil && needTarget {
		err = s.Resolve(ctx)
	}
	if err != nil {
		s.close()
		return nil, s.advise(err)
	}
	return s, nil
}

// advise adds a hint to the error of a speaker that stays silent.
func (s *session) advise(err error) error {
	if errors.Is(err, speaker.ErrNoData) {
		return fmt.Errorf("%w.\nIf this persists, power-cycle it or run: sonica finish-setup --speaker %s", err, s.IP)
	}
	return err
}

func (s *session) close() {
	if s.opts.verbose {
		time.Sleep(300 * time.Millisecond) // let trace print the last messages
	}
	s.Close()
}

// trace prints every message until the program exits.
func (s *session) trace() {
	for i := 0; ; i++ {
		p, err := s.Callbacks.Next(context.Background(), i)
		if err != nil {
			return
		}
		fmt.Fprintln(os.Stderr, "<<<", formatPush(p, s.opts.showPassword))
	}
}

func findSpeaker(ctx context.Context, addr string) (netip.Addr, error) {
	if addr != "" {
		ip, err := netip.ParseAddr(addr)
		if err != nil || !ip.Is4() {
			return netip.Addr{}, usageError("%q is not an IPv4 address", addr)
		}
		return ip, nil
	}
	found, err := discover.UDP(ctx, 5*time.Second, 500*time.Millisecond)
	if err != nil {
		return netip.Addr{}, err
	}
	switch len(found) {
	case 0:
		return netip.Addr{}, errors.New("no speaker found; specify its address with --speaker or try: sonica scan")
	case 1:
		return found[0].IP, nil
	}
	var list strings.Builder
	for _, r := range found {
		fmt.Fprintf(&list, "\n  %s  %s", r.IP, r.Name)
	}
	return netip.Addr{}, fmt.Errorf("several speakers found, choose one with --speaker:%s", &list)
}

// follow prints messages as they arrive until the time is up.
func (s *session) follow(ctx context.Context, mark int, wait time.Duration) (int, error) {
	waitCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	n := 0
	for ; ; mark++ {
		p, err := s.Callbacks.Next(waitCtx, mark)
		if err != nil {
			return n, ctx.Err()
		}
		if s.opts.verbose || slices.Contains(noise, p.Type) {
			continue // already shown by trace, or not interesting
		}
		n++
		fmt.Println(formatPush(p, s.opts.showPassword))
	}
}

package setup

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	"github.com/Zest101/sonica-setup/internal/speaker"
)

// Stage is an event: the scenario has moved on to its next step.
type Stage string

const (
	StageFinishing  Stage = "finishing"
	StageRestarting Stage = "restarting"
)

func (Stage) event() {}

// Result is a speaker that is ready to use.
type Result struct {
	IP     netip.Addr
	Target speaker.Target
	// RestartErr is set if the speaker works but could not be restarted. It
	// should then be power-cycled: a freshly set up speaker was once seen to
	// drop off the network until that was done.
	RestartErr error
	// RenameErr is set if the speaker works but kept its old name.
	RenameErr error
	// Rang is set if the speaker was told to play a sound, so that the user can
	// tell which one has been set up.
	Rang bool
}

// Complete finishes the setup of a speaker that has joined the network and
// restarts it. If name is not empty, the speaker is renamed first: until a
// restart it keeps answering searches with the old name. At the end the speaker plays a sound.
func Complete(ctx context.Context, ip netip.Addr, name string, on func(Event)) (Result, error) {
	on(StageFinishing)
	if err := Settle(ctx); err != nil {
		return Result{}, err
	}
	if _, err := Finish(ctx, ip); err != nil {
		return Result{}, err
	}
	res := Result{IP: ip}
	target, err := inspect(ctx, ip, func(s *speaker.Session) error {
		if name != "" {
			res.RenameErr = s.RenameAndVerify(ctx, name)
		}
		return ctx.Err()
	})
	if err != nil {
		return Result{}, err
	}
	res.Target = target

	on(StageRestarting)
	if _, err := inspect(ctx, ip, func(s *speaker.Session) error { return s.Restart(ctx, s.Target) }); err != nil {
		res.RestartErr = err
		return res, ctx.Err()
	}
	alive := func() bool {
		conn, err := net.DialTimeout("tcp4", netip.AddrPortFrom(ip, speaker.ControlPort).String(), time.Second)
		if err != nil {
			return false
		}
		conn.Close()
		return true
	}
	if err := waitRestart(ctx, alive, 300*time.Millisecond, 20*time.Second, time.Minute); err != nil {
		res.RestartErr = err
		return res, ctx.Err()
	}
	if err := Settle(ctx); err != nil {
		return res, err
	}
	if target, err = inspect(ctx, ip, nil); err != nil {
		res.RestartErr = err
		return res, ctx.Err()
	}
	res.Target = target
	if s, err := speaker.Open(ip); err == nil {
		res.Rang = s.Ring(ctx) == nil
		s.Close()
	}
	return res, nil
}

// inspect logs in, reads the speaker's names and runs do, if given.
func inspect(ctx context.Context, ip netip.Addr, do func(*speaker.Session) error) (speaker.Target, error) {
	s, err := speaker.Open(ip)
	if err != nil {
		return speaker.Target{}, err
	}
	defer s.Close()
	if err := s.Login(ctx); err != nil {
		return speaker.Target{}, err
	}
	if err := s.Resolve(ctx); err != nil {
		return speaker.Target{}, err
	}
	if do != nil {
		err = do(s)
	}
	return s.Target, err
}

// waitRestart waits for the speaker to disappear and then to come back.
func waitRestart(ctx context.Context, alive func() bool, poll, downWait, upWait time.Duration) error {
	until := func(want bool, limit time.Duration, failure string) error {
		for end := time.Now().Add(limit); alive() != want; {
			if time.Now().After(end) {
				return errors.New(failure)
			}
			if err := sleep(ctx, poll); err != nil {
				return err
			}
		}
		return nil
	}
	if err := until(false, downWait, "the speaker did not restart"); err != nil {
		return err
	}
	return until(true, upWait, "the speaker did not come back after a restart")
}

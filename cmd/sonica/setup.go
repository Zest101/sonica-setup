package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/Zest101/sonica-setup/internal/netinfo"
	"github.com/Zest101/sonica-setup/internal/setup"
	"github.com/Zest101/sonica-setup/internal/speaker"
)

type ipList []netip.Addr

func (l *ipList) String() string { return fmt.Sprint(*l) }

func (l *ipList) Set(s string) error {
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return err
	}
	if !ip.Is4() {
		return errors.New("an IPv4 address is required")
	}
	*l = append(*l, ip)
	return nil
}

func runSetup(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	var ips ipList
	fs.Var(&ips, "iface-ip", "local `address` to send from; repeatable (default: the Wi-Fi interface)")
	duration := fs.Duration("duration", 3*time.Minute, "how long to send")
	interval := fs.Duration("interval", 10*time.Millisecond, "period of the sending cycle")
	mode := fs.String("mode", string(setup.ModeBoth), "protocol `version`: v1, v2 or both")
	wired := fs.Bool("wired", false, "the speaker is connected with an Ethernet cable; no SSID needed")
	tag := fs.String("custom", "", "`tag` to send instead of (AP)&0 or (WD)&0, for example '(AP)&1' for a DAC")
	dryRun := fs.Bool("dry-run", false, "print the packets for a dummy password and exit")
	noFinish := fs.Bool("no-finish", false, "stop once the speaker has joined the network")
	name := fs.String("name", "", "new `name` for the speaker (default: keep the current one)")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}

	cfg := setup.Config{Mode: setup.Mode(*mode), Duration: *duration, Interval: *interval, Tag: setup.TagWiFi}
	switch {
	case *wired && len(pos) == 0:
		// The original app sends single spaces for a cable connection.
		cfg.SSID, cfg.Password, cfg.Tag = " ", " ", setup.TagWired
	case !*wired && len(pos) == 1:
		cfg.SSID = pos[0]
	default:
		return usageError("usage: sonica setup <SSID>  or  sonica setup --wired")
	}
	if *tag != "" {
		cfg.Tag = *tag
	}
	if *name != "" {
		if *name, err = speaker.CleanName(*name); err != nil {
			return usageError("%v", err)
		}
	}
	if *duration <= 0 || *interval <= 0 {
		return usageError("--duration and --interval must be positive")
	}

	wifi, wifiErr := netinfo.CurrentWiFi(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	cfg.IPs = ips
	if len(ips) == 0 {
		if wifiErr != nil {
			return fmt.Errorf("%w; specify the address of the Wi-Fi interface with --iface-ip", wifiErr)
		}
		if !wifi.IP.IsValid() {
			return fmt.Errorf("Wi-Fi interface %s has no IPv4 address", wifi.Interface)
		}
		cfg.IPs = []netip.Addr{wifi.IP}
	}

	if *dryRun {
		if !*wired {
			cfg.Password = "12345678"
		}
		return printPlan(cfg)
	}
	switch {
	case wifiErr != nil:
		fmt.Printf("Warning: cannot check the Wi-Fi mode (%v).\nSetup only works if Wi-Fi 6 (802.11ax) is off on the band this computer uses.\n", wifiErr)
	case wifi.BlocksElian():
		fmt.Printf("Warning: this computer is connected in %s mode, channel %s.\n"+
			"The speaker cannot hear it: turn Wi-Fi 6 (802.11ax) off for this band on the router during setup,\n"+
			"or switch this computer to a band without it.\n", wifi.PHYMode, wifi.Channel)
	}
	if !*wired {
		if cfg.Password, err = readPassword(ctx, cfg.SSID); err != nil {
			return err
		}
	}

	var from []string
	for _, ip := range cfg.IPs {
		from = append(from, ip.String())
	}
	fmt.Printf("Sending from %s for up to %s (Ctrl+C to stop). The speaker must be blinking blue.\n",
		strings.Join(from, ", "), cfg.Duration)
	found, err := setup.Connect(ctx, cfg, printEvent)
	fmt.Println()
	if errors.Is(err, setup.ErrNoAnswer) {
		return fmt.Errorf("%w. Check that:\n"+
			"  - the speaker is blinking blue (hold Mute and Volume- together to reset its network)\n"+
			"  - Wi-Fi 6 (802.11ax) is off on the band this computer uses\n"+
			"  - the network name and password are correct", err)
	}
	if err != nil {
		return err
	}
	fmt.Printf("Speaker connected: %s  %s  %s\n", found.Name, found.IP, found.MAC)
	if *noFinish {
		return nil
	}
	res, err := setup.Complete(ctx, found.IP, *name, printEvent)
	if err != nil {
		return fmt.Errorf("%w\nThe speaker is on the network; retry with: sonica finish-setup --speaker %s", err, found.IP)
	}
	fmt.Printf("Setup complete: %s\n", res.Target.Name)
	if res.RenameErr != nil {
		fmt.Printf("Warning: the speaker was not renamed (%v). Try: sonica rename %q\n", res.RenameErr, *name)
	}
	if res.RestartErr != nil {
		fmt.Printf("Warning: the speaker could not be restarted (%v).\nUnplug it and plug it in again, otherwise it may drop off the network.\n", res.RestartErr)
	}
	if res.Rang {
		fmt.Println("The speaker has just played a sound.")
	}
	return nil
}

func runFinish(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("finish-setup", flag.ContinueOnError)
	addr := fs.String("speaker", "", "IP `address` of the speaker (required)")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(*addr)
	if err != nil || len(pos) > 0 {
		return usageError("usage: sonica finish-setup --speaker <IP>")
	}
	return finish(ctx, ip)
}

func finish(ctx context.Context, ip netip.Addr) error {
	fmt.Printf("Finishing setup of %s...\n", ip)
	groups, err := setup.Finish(ctx, ip)
	if err != nil {
		return err
	}
	fmt.Println("Setup complete.")
	printGroups(groups)
	return nil
}

func printGroups(groups []speaker.Group) {
	for _, g := range groups {
		fmt.Printf("  group %s\n", g.Name)
		for _, s := range g.Speakers {
			fmt.Printf("    %s  %s  %s\n", s.Name, s.IP, s.MAC)
		}
	}
}

func printEvent(e setup.Event) {
	switch e := e.(type) {
	case setup.Sending:
		fmt.Printf("\r  sent %d, failed %d, %.0f s left   ", e.Sent, e.Failed, e.Remaining.Seconds())
	case setup.Stage:
		switch e {
		case setup.StageFinishing:
			fmt.Println("Finishing setup...")
		case setup.StageRestarting:
			fmt.Println("Restarting the speaker (about 20 seconds)...")
		}
	case setup.Listening:
		fmt.Printf("\nTime is up, listening for another %s...", e.For)
	}
}

func printPlan(cfg setup.Config) error {
	p, err := setup.NewPlan(cfg)
	if err != nil {
		return err
	}
	fmt.Printf("custom: %q\n", p.Custom)
	if p.V1 != nil {
		fmt.Printf("V1 packet (%d bytes): %x\n", len(p.V1), p.V1)
	}
	if p.V2 != nil {
		fmt.Printf("V2 packet (%d bytes): %x\n", len(p.V2), p.V2)
	}
	for _, seq := range p.Sequences {
		fmt.Println("  --")
		for _, d := range seq {
			fmt.Println("  ", d.Addr, d.Size)
		}
	}
	return nil
}

// readPassword asks twice on a terminal, otherwise reads one line from stdin.
func readPassword(ctx context.Context, ssid string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("no password on standard input")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	// ReadPassword turns echo off and cannot be interrupted, so on Ctrl+C it is
	// abandoned and the terminal is restored here.
	state, err := term.GetState(fd)
	if err != nil {
		return "", err
	}
	defer term.Restore(fd, state)
	ask := func(prompt string) (string, error) {
		fmt.Print(prompt)
		type result struct {
			password []byte
			err      error
		}
		done := make(chan result, 1)
		go func() {
			b, err := term.ReadPassword(fd)
			done <- result{b, err}
		}()
		defer fmt.Println()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case r := <-done:
			return string(r.password), r.err
		}
	}
	first, err := ask(fmt.Sprintf("Password for %q: ", ssid))
	if err != nil || first == "" {
		return first, err
	}
	second, err := ask("Repeat the password: ")
	if err != nil {
		return "", err
	}
	if first != second {
		return "", errors.New("the passwords do not match, nothing was sent")
	}
	return first, nil
}

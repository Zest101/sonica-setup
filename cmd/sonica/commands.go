package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Zest101/sonica-setup/internal/discover"
	"github.com/Zest101/sonica-setup/internal/speaker"
)

type command struct {
	name, args, help string
	min, max         int  // number of positional arguments
	target           bool // needs the speaker's name, MAC and group
	flags            func(*flag.FlagSet, *options)
	run              func(ctx context.Context, s *session, args []string) error
}

func info(name, help, event string, msgType int) command {
	return command{name: name, help: help, target: true, run: func(ctx context.Context, s *session, _ []string) error {
		return s.show(ctx, 8*time.Second, func(ctx context.Context) error { return s.RequestInfo(ctx, s.Target, event) }, msgType)
	}}
}

var commands = []command{
	info("about", "model, firmware and network", "getAboutInfo", speaker.MsgAbout),
	{name: "setup-info", help: "overview of the settings", run: func(ctx context.Context, s *session, _ []string) error {
		return s.show(ctx, 8*time.Second, s.RequestSetupInfo, speaker.MsgSetupInfo)
	}},
	info("version", "firmware version", "getSpeakerVersion", speaker.MsgVersion),
	info("indicator", "indicator light settings", "getIndicatorInfo", speaker.MsgIndicatorInfo),
	info("eq", "sound effect settings", "getSoundEffectInfo", speaker.MsgSoundEffect),
	info("bluetooth", "Bluetooth settings", "getBluetoothInfo", speaker.MsgBluetoothInfo),
	{name: "groups", help: "groups and their speakers", run: func(ctx context.Context, s *session, _ []string) error {
		return s.show(ctx, 8*time.Second, s.RequestGroups, speaker.MsgGroupList)
	}},
	{name: "volume", args: "[0-100]", help: "show or set the volume", max: 1, target: true, run: runVolume},
	{name: "mute", help: "mute the speaker", target: true, run: func(ctx context.Context, s *session, _ []string) error {
		return accepted(s.SetMute(ctx, s.Target, true))
	}},
	{name: "unmute", help: "unmute the speaker", target: true, run: func(ctx context.Context, s *session, _ []string) error {
		return accepted(s.SetMute(ctx, s.Target, false))
	}},
	{name: "ring", help: "play a sound to locate the speaker", run: func(ctx context.Context, s *session, _ []string) error {
		return accepted(s.Ring(ctx))
	}},
	{name: "rename", args: "<name>", help: "change the visible name", min: 1, max: 1, target: true, run: runRename},
	{name: "wifi-scan", help: "networks the speaker can see", run: func(ctx context.Context, s *session, _ []string) error {
		return s.show(ctx, 20*time.Second, s.ScanWiFi, speaker.MsgScanResult)
	}},
	{name: "connect-ap", args: "<SSID>", help: "move the speaker to another Wi-Fi network", min: 1, max: 1, target: true, run: runConnectAP},
	{name: "get-elian", help: "network data the speaker shares with new speakers",
		flags: func(fs *flag.FlagSet, o *options) {
			fs.BoolVar(&o.showPassword, "show-password", false, "print the Wi-Fi password")
		},
		run: func(ctx context.Context, s *session, _ []string) error {
			return s.show(ctx, 8*time.Second, s.RequestElian, speaker.MsgElianData)
		}},
	{name: "restart", help: "restart the speaker, keeping its settings", target: true, run: func(ctx context.Context, s *session, _ []string) error {
		return accepted(s.Restart(ctx, s.Target))
	}},
	{name: "reset", args: "<network|settings|factory>", help: "erase settings; the speaker must be set up again", min: 1, max: 1, target: true,
		flags: func(fs *flag.FlagSet, o *options) { fs.BoolVar(&o.yes, "yes", false, "do not ask for confirmation") },
		run:   runReset},
	{name: "raw", args: "<command> [JSON]", help: "send any command and print what comes back", min: 1, max: 2, run: runRaw},
	{name: "listen", help: "print messages from the speaker (1 minute by default)", run: func(ctx context.Context, s *session, _ []string) error {
		_, err := s.follow(ctx, 0, s.opts.waitOr(time.Minute))
		return err
	}},
}

func (c command) execute(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet(c.name, flag.ContinueOnError)
	var o options
	o.register(fs)
	if c.flags != nil {
		c.flags(fs, &o)
	}
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < c.min || len(pos) > c.max {
		return usageError("usage: %s", strings.TrimSpace("sonica "+c.name+" "+c.args))
	}
	if err := c.check(pos); err != nil {
		return err
	}
	s, err := openSession(ctx, o, c.target)
	if err != nil {
		return err
	}
	defer s.close()
	return s.advise(c.run(ctx, s, pos))
}

// check rejects bad arguments before anything is sent.
func (c command) check(args []string) error {
	if len(args) == 0 {
		return nil
	}
	switch c.name {
	case "volume":
		if v, err := strconv.Atoi(args[0]); err != nil || v < 0 || v > 100 {
			return usageError("the volume must be a whole number from 0 to 100")
		}
	case "rename":
		if _, err := speaker.CleanName(args[0]); err != nil {
			return usageError("%v", err)
		}
	case "reset":
		if _, ok := resetLevels[args[0]]; !ok {
			return usageError("usage: sonica reset <network|settings|factory>")
		}
	case "raw":
		if len(args) > 1 {
			var m map[string]any
			if err := json.Unmarshal([]byte(args[1]), &m); err != nil || m == nil {
				return usageError("the second argument must be a JSON object")
			}
		}
	}
	return nil
}

func (s *session) show(ctx context.Context, wait time.Duration, send func(context.Context) error, msgType int) error {
	p, err := s.Ask(ctx, s.opts.waitOr(wait), send, msgType)
	if err != nil {
		return err
	}
	if !s.opts.verbose {
		fmt.Println(formatPush(p, s.opts.showPassword))
	}
	return nil
}

func accepted(err error) error {
	if err == nil {
		fmt.Println("The speaker accepted the command.")
	}
	return err
}

func runVolume(ctx context.Context, s *session, args []string) error {
	request := func(ctx context.Context) error { return s.RequestVolumes(ctx, s.Target) }
	if len(args) == 0 {
		return s.show(ctx, 8*time.Second, request, speaker.MsgVolumeList)
	}
	want, _ := strconv.Atoi(args[0]) // validated by check
	if err := s.SetVolume(ctx, s.Target, want); err != nil {
		return err
	}
	// The speaker keeps reporting the old volume for a moment.
	got := -1
	for range 6 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
		p, err := s.Ask(ctx, s.opts.waitOr(8*time.Second), request, speaker.MsgVolumeList)
		if err != nil {
			return err
		}
		if v, ok := p.Volume(s.Target.MAC); ok {
			if got = v; got == want {
				fmt.Printf("Volume: %d\n", got)
				return nil
			}
		}
	}
	return fmt.Errorf("the speaker accepted the command but still reports volume %d", got)
}

func runRename(ctx context.Context, s *session, args []string) error {
	old := s.Target.Name
	if err := s.RenameAndVerify(ctx, strings.TrimSpace(args[0])); err != nil {
		return err
	}
	fmt.Printf("Renamed: %s -> %s\n", old, s.Target.Name)
	return nil
}

// runConnectAP moves the speaker to another network. The speaker may announce
// itself, but often does not, so it is also asked which network it is in.
func runConnectAP(ctx context.Context, s *session, args []string) error {
	ssid := args[0]
	password, err := readPassword(ctx, ssid)
	if err != nil {
		return err
	}
	wait := s.opts.waitOr(90 * time.Second)
	reports, err := speaker.ListenReports()
	if err != nil {
		return err
	}
	defer reports.Close()
	mark := s.Callbacks.Mark()
	if err := s.JoinWiFi(ctx, ssid, password); err != nil {
		return err
	}
	fmt.Printf("Waiting up to %s for the speaker to join %q...\n", wait, ssid)

	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	announced := make(chan speaker.Report, 1)
	go func() {
		if r, err := speaker.ReadReport(reports); err == nil {
			announced <- r
		}
	}()
	go func() {
		if p, err := s.Callbacks.WaitFor(ctx, mark, speaker.MsgJoinResult); err == nil && !s.opts.verbose {
			fmt.Println(formatPush(p, false))
		}
	}()

	current, answers := "", false // what the speaker said last
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case r := <-announced:
			fmt.Printf("Speaker connected: %s  %s  %s\n", r.Name, r.IP, r.MAC)
			return nil
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				return ctx.Err()
			}
			if answers {
				return fmt.Errorf("the speaker did not switch, it is still in %q. It does not say why; the password may be wrong.\n"+
					"If its light keeps blinking orange, run: sonica restart", current)
			}
			return errors.New("the speaker no longer answers at its old address. Look for it with sonica scan.\n" +
				"If it is found but does not answer, power-cycle it. If it blinks orange and is not found, reset its network and run setup again")
		case <-tick.C:
			p, err := s.Ask(ctx, 3*time.Second, func(ctx context.Context) error {
				return s.RequestInfo(ctx, s.Target, "getAboutInfo")
			}, speaker.MsgAbout)
			if ctx.Err() != nil {
				continue // keep the last known answer
			}
			if answers = err == nil; answers {
				if current = p.SSID(); current == ssid {
					fmt.Printf("The speaker is in %q at %s.\n", ssid, s.IP)
					return nil
				}
			}
		}
	}
}

var resetLevels = map[string]speaker.ResetLevel{
	"network": speaker.ResetNetwork, "settings": speaker.ResetSettings, "factory": speaker.ResetFactory,
}

func runReset(ctx context.Context, s *session, args []string) error {
	if !s.opts.yes {
		fmt.Printf("This erases the %s settings of %s (%s).\nThe speaker will leave the network and must be set up again. Type \"yes\" to continue: ",
			args[0], s.Target.Name, s.IP)
		answer := make(chan string, 1)
		go func() {
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			answer <- strings.TrimSpace(line)
		}()
		select {
		case <-ctx.Done():
			fmt.Println()
			return ctx.Err()
		case a := <-answer:
			if a != "yes" {
				return errors.New("not confirmed, nothing was erased")
			}
		}
	}
	return accepted(s.Reset(ctx, s.Target, resetLevels[args[0]]))
}

func runRaw(ctx context.Context, s *session, args []string) error {
	params := map[string]any{}
	if len(args) > 1 {
		dec := json.NewDecoder(strings.NewReader(args[1]))
		dec.UseNumber() // keep numbers exactly as typed
		if err := dec.Decode(&params); err != nil {
			return err
		}
	}
	mark := s.Callbacks.Mark()
	if err := s.Send(ctx, "/"+strings.TrimPrefix(args[0], "/"), params); err != nil {
		return err
	}
	n, err := s.follow(ctx, mark, s.opts.waitOr(8*time.Second))
	if err == nil && n == 0 && !s.opts.verbose {
		fmt.Println("The speaker accepted the command and sent no data.")
	}
	return err
}

func runDiscover(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("discover", flag.ContinueOnError)
	wait := fs.Duration("wait", 5*time.Second, "how long to search")
	if pos, err := parseArgs(fs, args); err != nil {
		return err
	} else if len(pos) > 0 {
		return usageError("usage: sonica discover")
	}
	found, err := discover.UDP(ctx, *wait, *wait)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return errors.New("no speakers answered; try: sonica scan")
	}
	for _, r := range found {
		fmt.Printf("%s  %s  %s\n", r.IP, r.MAC, r.Name)
	}
	return nil
}

func runScan(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	if pos, err := parseArgs(fs, args); err != nil {
		return err
	} else if len(pos) > 0 {
		return usageError("usage: sonica scan")
	}
	fmt.Printf("Trying port %d on every address of the local network...\n", speaker.ControlPort)
	found, err := discover.Sweep(ctx)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return errors.New("nothing found")
	}
	for _, ip := range found {
		fmt.Println(ip)
	}
	return nil
}

func printUsage(w io.Writer) {
	line := func(name, help string) { fmt.Fprintf(w, "  %-34s %s\n", name, help) }
	fmt.Fprint(w, "Usage: sonica <command> [options]\n\nFirst-time setup:\n")
	line("setup <SSID>", "connect a speaker in setup mode (blinking blue) to Wi-Fi")
	line("setup --wired", "same, for a speaker connected with an Ethernet cable")
	line("finish-setup --speaker <IP>", "repeat the last setup step")
	fmt.Fprint(w, "\nSearch:\n")
	line("discover", "ask speakers to report themselves")
	line("scan", "try every address of the local network (slower)")
	fmt.Fprint(w, "\nControl:\n")
	for _, c := range commands {
		line(strings.TrimSpace(c.name+" "+c.args), c.help)
	}
	fmt.Fprint(w, "\nRun \"sonica <command> -h\" for options.\n")
}

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"slices"
	"strings"
	"testing"

	"github.com/Zest101/sonica-setup/internal/speaker"
)

func TestParseArgsAllowsAnyOrder(t *testing.T) {
	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	v := fs.Bool("v", false, "")
	pos, err := parseArgs(fs, []string{"a", "-v", "b"})
	if err != nil || !*v || !slices.Equal(pos, []string{"a", "b"}) {
		t.Errorf("got %v, %v, %v", pos, *v, err)
	}
}

func TestPasswordIsHidden(t *testing.T) {
	p := speaker.Push{Type: speaker.MsgElianData, Data: json.RawMessage(`{"msgType":3300,"ssid":"Net","pwd":"s3cret"}`)}
	if s := formatPush(p, false); strings.Contains(s, "s3cret") || !strings.Contains(s, "Net") {
		t.Errorf("got %s", s)
	}
	if s := formatPush(p, true); !strings.Contains(s, "s3cret") {
		t.Errorf("got %s", s)
	}
}

func TestMuteFlagIsInverted(t *testing.T) {
	p := speaker.Push{Type: speaker.MsgVolumeList, Data: json.RawMessage(`{"speakerVolumeList":[{"speakerMute":true}]}`)}
	if s := formatPush(p, false); !strings.Contains(s, "muted=false") || strings.Contains(s, "speakerMute") {
		t.Errorf("got %s", s)
	}
}

func TestBadArgumentsAreRejectedBeforeConnecting(t *testing.T) {
	for _, args := range [][]string{
		{"volume", "101"}, {"volume", "loud"}, {"rename", " "}, {"rename", "a/b"}, {"rename"},
		{"reset", "all"}, {"raw", "/x", "[1]"}, {"about", "extra"}, {"nonsense"},
	} {
		if err := run(t.Context(), args); !errors.Is(err, errUsage) {
			t.Errorf("%v: got %v", args, err)
		}
	}
}

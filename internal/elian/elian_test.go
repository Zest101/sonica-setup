package elian

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// golden.json was produced by an independent implementation that is known to
// set up a real speaker. All names and passwords in it are made up.
func TestGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, SSID, Password, Custom, V1, V2 string
		Lists                                [][]string
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no golden cases")
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			c := Credentials{tc.SSID, tc.Password, tc.Custom}
			v1, err := PacketV1(c)
			if err != nil {
				t.Fatal(err)
			}
			v2, err := PacketV2(c)
			if err != nil {
				t.Fatal(err)
			}
			if got := hex.EncodeToString(v1); got != tc.V1 {
				t.Errorf("V1\n got %s\nwant %s", got, tc.V1)
			}
			if got := hex.EncodeToString(v2); got != tc.V2 {
				t.Errorf("V2\n got %s\nwant %s", got, tc.V2)
			}
			seqs := append(SequencesV1(v1), SequencesV2(v2)...)
			if len(seqs) != len(tc.Lists) {
				t.Fatalf("got %d sequences, want %d", len(seqs), len(tc.Lists))
			}
			for i, seq := range seqs {
				var got []string
				for _, d := range seq {
					got = append(got, fmt.Sprintf("%s %d", d.Addr, d.Size))
				}
				if !slices.Equal(got, tc.Lists[i]) {
					t.Errorf("sequence %d\n got %v\nwant %v", i, got, tc.Lists[i])
				}
			}
		})
	}
}

func TestLimits(t *testing.T) {
	for _, c := range []Credentials{
		{},
		{SSID: strings.Repeat("s", 33)},
		{SSID: "x", Password: strings.Repeat("p", 65)},
	} {
		if _, err := PacketV1(c); err == nil {
			t.Errorf("PacketV1(%+v) succeeded", c)
		}
		if _, err := PacketV2(c); err == nil {
			t.Errorf("PacketV2(%+v) succeeded", c)
		}
	}
}

type fakeConn struct {
	err  error
	sent []string
}

func (f *fakeConn) WriteTo(p []byte, a net.Addr) (int, error) {
	f.sent = append(f.sent, fmt.Sprintf("%s %d", a, len(p)))
	return len(p), f.err
}

func TestBroadcastInterleavesSequences(t *testing.T) {
	seqs := SequencesV2([]byte{1, 2, 3, 4})
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	conn := &fakeConn{}
	if err := Broadcast(ctx, []PacketWriter{conn}, seqs, time.Millisecond, func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"234.18.18.18:8888 18", "234.21.1.2:8888 19",
		"234.19.19.19:8888 19", "234.22.3.4:8888 19",
		"234.20.20.20:8888 19", "234.21.1.2:8888 19",
	}
	if len(conn.sent) < len(want) || !slices.Equal(conn.sent[:len(want)], want) {
		t.Errorf("got %v, want prefix %v", conn.sent, want)
	}
}

func TestBroadcastGivesUpWhenNothingCanBeSent(t *testing.T) {
	boom := errors.New("no route to host")
	err := Broadcast(t.Context(), []PacketWriter{&fakeConn{err: boom}}, SequencesV2([]byte{1, 2}), 0, func(Progress) {})
	if !errors.Is(err, boom) {
		t.Errorf("got %v, want %v", err, boom)
	}
}

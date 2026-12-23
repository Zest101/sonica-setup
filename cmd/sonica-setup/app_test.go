package main

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/Zest101/sonica-setup/internal/elian"
	"github.com/Zest101/sonica-setup/internal/setup"
)

func TestRequestConfig(t *testing.T) {
	good := Request{IP: "192.168.1.91", SSID: "Net", Password: "password"}
	if cfg, err := good.config(); err != nil || cfg.SSID != "Net" || cfg.Tag != setup.TagWiFi {
		t.Errorf("got %+v, %v", cfg, err)
	}
	if cfg, err := (Request{IP: "192.168.1.91", Wired: true}).config(); err != nil || cfg.SSID != " " || cfg.Tag != setup.TagWired {
		t.Errorf("wired: %+v, %v", cfg, err)
	}
	for _, r := range []Request{
		{SSID: "Net", Password: "password"},
		{IP: "192.168.1.91", Password: "password"},
		{IP: "192.168.1.91", SSID: "Net", Password: "short"},
	} {
		if _, err := r.config(); err == nil {
			t.Errorf("%+v was accepted", r)
		}
	}
}

func TestFailureCodes(t *testing.T) {
	for want, err := range map[string]error{
		"canceled": context.Canceled, "no-answer": setup.ErrNoAnswer,
		"cannot-send": fmt.Errorf("%w: x", elian.ErrCannotSend), "error": errors.New("x"),
	} {
		if got := failure("error", err).Code; got != want {
			t.Errorf("%v: got %s, want %s", err, got, want)
		}
	}
}

func TestOneOperationAtATime(t *testing.T) {
	a := &App{ctx: t.Context()}
	ctx, done, err := a.begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.begin(); err == nil {
		t.Error("a second operation was allowed")
	}
	a.Cancel()
	if ctx.Err() == nil {
		t.Error("Cancel had no effect")
	}
	done()
	if _, _, err := a.begin(); err != nil {
		t.Error(err)
	}
}

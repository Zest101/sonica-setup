package main

import "testing"

func TestBadNameIsRejectedBeforeSending(t *testing.T) {
	a := &App{ctx: t.Context()}
	o := a.Setup(Request{IP: "192.168.1.91", SSID: "Net", Password: "password", Name: "a/b"})
	if o.Code != "invalid" {
		t.Errorf("got %+v", o)
	}
}

package main

import (
	"bytes"
	"context"
	"fmt"
	"github.com/emiago/diago"
	"github.com/emiago/diago/media"
	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"github.com/zaf/g711"
	"strings"
	"testing"
	"time"
)

func TestDialRules(t *testing.T) {
	users := []Extension{{ID: "1001", Enabled: true, Outbound: true}, {ID: "1002", Enabled: true}, {ID: "1003"}}
	for _, tc := range []struct{ policy, from, num, want string }{
		{"off", "1001", "10086", "block"}, {"all", "1001", "10086", "mobile"}, {"all", "1002", "10086", "block"}, {"allow", "1001", "10086", "mobile"}, {"allow", "1001", "100861", "block"}, {"allow", "1001", "13800000000", "mobile"}, {"allow", "1001", "+8613800000000", "block"}, {"deny", "1001", "400123", "block"}, {"deny", "1001", "008613900000000", "block"}, {"deny", "1001", "+8613900000000", "block"}, {"deny", "1001", "10086", "mobile"}, {"off", "1002", "1001", "internal"}, {"all", "1001", "1003", "block"}, {"all", "1001", "1001", "block"}, {"all", "1001", "abc", "block"}, {"all", "1003", "1001", "block"}} {
		s := SIP{Users: users, Policy: tc.policy, Allow: "10086，138* 10086", Deny: "400*；13900000000"}
		preview, e := handle(Request{Op: "previewDial", Value: tc.from, Number: tc.num, SIP: s})
		if e != nil {
			t.Fatal(e)
		}
		if s.validatePolicy() != nil || s.Allow != "10086\n138*" {
			t.Fatal(s.Allow)
		}
		kind, reason := s.decide(tc.from, tc.num)
		if kind != tc.want || preview["kind"] != kind || preview["reason"] != reason {
			t.Fatal(tc, preview)
		}
	}
	for _, s := range []SIP{{Policy: "unknown"}, {Policy: "allow"}, {Policy: "deny"}, {Policy: "allow", Allow: "*"}, {Policy: "deny", Deny: "12*3"}} {
		if s.validatePolicy() == nil {
			t.Fatal(s)
		}
	}
	for _, test := range []struct{ raw, policy string }{{"", "off"}, {"10086", "allow"}} {
		s := SIP{Allow: test.raw}
		if s.validatePolicy() != nil || s.Policy != test.policy {
			t.Fatal(s)
		}
	}
}
func TestRecentCalls(t *testing.T) {
	isolateCallHistory(t)
	for i := 0; i < 52; i++ {
		c := newCall("呼出", fmt.Sprint(i), "13900001234")
		c.blocked("匹配黑名单 13900001234")
		c.finish()
	}
	rows, page, pages, warning := recentCalls(0)
	if len(rows) != callPageSize || page != 0 || pages != 3 || warning != "" ||
		rows[0].Extension != "51" || rows[0].Number != "13900001234" || strings.Contains(rows[0].Result, "139") {
		t.Fatal(rows, page, pages, warning)
	}
	for _, number := range []string{"+8613800138000", "1234"} {
		inbound := newCall("来电", "", number)
		inbound.finish()
		loadCallHistory()
		rows, _, _, _ := recentCalls(0)
		if got := rows[0].Number; got != number {
			t.Fatalf("incoming caller ID = %q, want %q", got, number)
		}
	}
	rows, page, pages, _ = recentCalls(90)
	if len(rows) != 4 || page != 2 || pages != 3 || rows[3].Extension != "0" {
		t.Fatal("oldest entries lost", rows, page, pages)
	}
	if _, err := handle(Request{Op: "clearCalls"}); err == nil {
		t.Fatal("clear accepted without confirmation")
	}
	if _, err := handle(Request{Op: "clearCalls", Confirm: "clear"}); err != nil {
		t.Fatal(err)
	}
	loadCallHistory()
	if rows, _, _, _ := recentCalls(0); len(rows) != 0 {
		t.Fatal("cleared entries returned", rows)
	}
}
func isolateCallHistory(t *testing.T) {
	t.Helper()
	old := dir
	dir = t.TempDir()
	loadCallHistory()
	t.Cleanup(func() {
		dir = old
		loadCallHistory()
	})
}
func TestCounters(t *testing.T) {
	eps := []Endpoint{{Network: "wan", Device: "eth1"}, {Network: "wwan_6", Device: "rmnet0"}, {Network: "wwan_4", Device: "rmnet0"}}
	if wwanDevice(eps) != "rmnet0" || wwanDevice(eps[:1]) != "" {
		t.Fatal(eps)
	}
	u := Usage{}
	collect := func(p string, rx, tx uint64) { u.collect(time.Now(), p, "rmnet0", "a", 1, rx, tx, false) }
	collect("1", 100, 200)
	collect("1", 120, 250)
	collect("1", 10, 260)
	if u.RX != 30 || u.TX != 60 {
		t.Fatal(u)
	}
	collect("2", 11, 280)
	if u.RX != 0 || u.TX != 0 {
		t.Fatal(u)
	}
}
func TestKeys(t *testing.T) {
	old := at
	defer func() { at = old }()
	keys := make(chan rune, 4)
	for _, v := range "#x27" {
		keys <- v
	}
	close(keys)
	calls := ""
	id := "1"
	at = func(cmd string) (string, error) {
		if cmd == "AT+CLCC" {
			return `+CLCC: ` + id + `,0,0,0,0,"10086",129`, nil
		}
		calls += cmd
		id = "2"
		return "OK", nil
	}
	l := Line{id: "1", dir: "0", num: "10086"}
	l.sendKeys(context.Background(), keys)
	if calls != "AT+VTS=#" {
		t.Fatal(calls)
	}
}
func TestTwoExtensions(t *testing.T) {
	isolateCallHistory(t)
	const ip = "127.0.0.1"
	const pass = "local-fixture-123"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := SIP{Mode: "local", Enabled: true, Route: "off", Policy: "off", Timeout: 5, Users: []Extension{{ID: "101", Password: pass, Enabled: true}, {ID: "102", Password: pass, Enabled: true}}}
	exited := make(chan error, 1)
	go func() { exited <- serveSip(ctx, s, Endpoint{IP: ip, Device: "lo", Subnet: "127.0.0.1/32"}) }()
	for !registered.Load() {
		select {
		case e := <-exited:
			t.Fatal(e)
		case <-ctx.Done():
			t.Fatal("not ready")
		case <-time.After(time.Millisecond * 10):
		}
	}
	defer func() { cancel(); <-exited }()
	answered := make(chan *diago.DialogMedia, 1)
	var caller *diago.Diago
	for i, u := range s.Users {
		ua, e := sipgo.NewUA(sipgo.WithUserAgent(u.ID), sipgo.WithUserAgentHostname(ip))
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { ua.Close() })
		codec := []media.Codec{media.CodecAudioAlaw, media.CodecAudioUlaw}[i]
		dg := diago.NewDiago(ua, diago.WithTransport(diago.Transport{Transport: "udp", BindHost: ip, BindPort: 17061 + i}), diago.WithMediaConfig(diago.MediaConfig{Codecs: []media.Codec{codec, media.CodecTelephoneEvent8000}}))
		if e = dg.ServeBackground(ctx, func(d *diago.DialogServerSession) {
			m, e := d.Answer(diago.AnswerOptions{})
			if e != nil {
				return
			}
			answered <- m
			select {
			case <-ctx.Done():
			case <-d.Context().Done():
			}
		}); e != nil {
			t.Fatal(e)
		}
		reg, e := dg.RegisterTransaction(ctx, sip.Uri{Host: ip, User: u.ID, Port: 5062}, diago.RegisterOptions{Username: u.ID, Password: pass, Expiry: time.Minute})
		if e != nil {
			t.Fatal(e)
		}
		if e = reg.Register(ctx); e != nil {
			t.Fatal(e)
		}
		if i == 0 {
			caller = dg
		}
	}
	if len(server.Load().snapshot()) != 2 {
		t.Fatal("registration")
	}
	opts := diago.InviteOptions{Username: "101", Password: pass}
	_, _, e := caller.Invite(ctx, sip.Uri{Host: ip, User: "12345", Port: 5062}, opts)
	if e == nil || !strings.Contains(e.Error(), "403") {
		t.Fatal("policy", e)
	}
	d, a, e := caller.Invite(ctx, sip.Uri{Host: ip, User: "102", Port: 5062}, opts)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	defer hangup(d)
	var b *diago.DialogMedia
	select {
	case b = <-answered:
	case <-ctx.Done():
		t.Fatal("answer")
	}
	exchange := func(src, dst *diago.DialogMedia, in, want byte) {
		t.Helper()
		w, _ := src.AudioWriter()
		r, _ := dst.AudioReader()
		result := make(chan []byte, 1)
		go func() { p := make([]byte, 1600); n, _ := r.Read(p); result <- p[:n] }()
		for i := 0; i < 4; i++ {
			if _, e = w.Write(bytes.Repeat([]byte{in}, 160)); e != nil {
				t.Fatal(e)
			}
		}
		select {
		case got := <-result:
			if len(got) != 160 || got[10] != want {
				t.Fatalf("relay %d bytes, want %d", len(got), want)
			}
		case <-ctx.Done():
			t.Fatal("rtp timeout")
		}
	}
	exchange(a, b, 0xaa, g711.Alaw2UlawFrame(0xaa))
	exchange(b, a, 0xaa, g711.Ulaw2AlawFrame(0xaa))
}

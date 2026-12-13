package main

import (
	"bytes"
	"context"
	"github.com/emiago/diago"
	"github.com/emiago/diago/media"
	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"github.com/zaf/g711"
	"strings"
	"testing"
	"time"
)

func TestRouting(t *testing.T) {
	old := at
	defer func() { at = old }()
	at = func(cmd string) (string, error) { return "+CLCC: 3,1,4,0,0,\"+8612345678901\",145\nOK", nil }
	c, e := current()
	if e != nil || c.id != "3" || c.state != "4" || c.number != "+8612345678901" {
		t.Fatal(c, e)
	}
	if _, e := handle(Request{Op: "lock", Value: "10"}); e != busy {
		t.Fatal("lock during call")
	}
	if _, e := handle(Request{Op: "at", Value: "AT\rAT"}); e != bad {
		t.Fatal("terminal line validation")
	}
	f := Forward{Target: "12345678901", Keyword: "测试"}
	if matches(SMS{Sender: c.number, Content: "测试"}, f) || matches(SMS{Sender: "12345", Content: "[PHX] 测试"}, f) || !matches(SMS{Sender: "12345", Content: "测试"}, f) {
		t.Fatal("forward rules")
	}
	if period(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 28) != "2025-12-28" {
		t.Fatal("rollover")
	}
	for _, codec := range []struct {
		enc func(int16) byte
		dec func(byte) int16
	}{{g711.EncodeAlawFrame, g711.DecodeAlawFrame}, {g711.EncodeUlawFrame, g711.DecodeUlawFrame}} {
		var prev int16
		b := bytes.Repeat([]byte{codec.enc(4000)}, 160)
		p := up(b, codec.dec, &prev)
		if len(p) != 640 || !bytes.Equal(down(p, codec.enc)[1:], b[1:]) {
			t.Fatal("g711")
		}
	}
}
func TestLocalSIP(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	ua, e := sipgo.NewUA(sipgo.WithUserAgent("pbx"))
	if e != nil {
		t.Fatal(e)
	}
	defer ua.Close()
	srv, e := sipgo.NewServer(ua)
	if e != nil {
		t.Fatal(e)
	}
	srv.OnRegister(func(req *sip.Request, tx sip.ServerTransaction) {
		r := sip.NewResponseFromRequest(req, 200, "OK", nil)
		if req.GetHeader("Authorization") == nil {
			r = sip.NewResponseFromRequest(req, 401, "Unauthorized", nil)
			r.AppendHeader(sip.NewHeader("WWW-Authenticate", `Digest realm="test", nonce="phx-test", algorithm=MD5, qop="auth"`))
		}
		tx.Respond(r)
	})
	opts := diago.WithMediaConfig(diago.MediaConfig{Codecs: []media.Codec{media.CodecAudioAlaw}})
	pbx := diago.NewDiago(ua, diago.WithServer(srv), diago.WithTransport(diago.Transport{Transport: "udp", BindHost: "127.0.0.1", BindPort: 15062}), opts)
	if e = pbx.ServeBackground(ctx, func(d *diago.DialogServerSession) { d.Respond(486, "Busy", nil) }); e != nil {
		t.Fatal(e)
	}
	exited := make(chan error, 1)
	go func() {
		exited <- runSip(ctx, SIP{Host: "127.0.0.1", Port: 15062, User: "1101", Password: "localTest"}, "127.0.0.1", "lo")
	}()
	for !registered.Load() {
		select {
		case e := <-exited:
			t.Fatal(e)
		case <-ctx.Done():
			t.Fatal("register timeout")
		case <-time.After(20 * time.Millisecond):
		}
	}
	_, _, e = pbx.Invite(ctx, sip.Uri{User: "99999", Host: "127.0.0.1", Port: 5062}, diago.InviteOptions{})
	if e == nil || !strings.Contains(e.Error(), "403") {
		t.Fatalf("unexpected response: %v", e)
	}
	cancel()
	<-exited
}
func TestLocalRTP(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	a, _ := sipgo.NewUA(sipgo.WithUserAgent("pbx"))
	defer a.Close()
	b, _ := sipgo.NewUA(sipgo.WithUserAgent("line"))
	defer b.Close()
	opts := diago.WithMediaConfig(diago.MediaConfig{Codecs: []media.Codec{media.CodecAudioAlaw, media.CodecTelephoneEvent8000}})
	pbx := diago.NewDiago(a, diago.WithTransport(diago.Transport{Transport: "udp", BindHost: "127.0.0.1", BindPort: 15064}), opts)
	gw := diago.NewDiago(b, diago.WithTransport(diago.Transport{Transport: "udp", BindHost: "127.0.0.1", BindPort: 15065}), opts)
	oldAT := at
	pressed := make(chan string, 4)
	at = func(cmd string) (string, error) {
		if cmd == "AT+CLCC" {
			return `+CLCC: 1,0,0,0,0,"10086",129`, nil
		}
		pressed <- cmd
		return "OK", nil
	}
	ended := make(chan struct{})
	defer func() {
		cancel()
		select {
		case <-ended:
		case <-time.After(time.Second):
			t.Error("bridge did not stop")
		}
		at = oldAT
	}()
	line := Line{id: "1", dir: "0", num: "10086", capture: make(chan []byte, 12), play: make(chan []byte, 12), done: make(chan struct{})}
	if e := gw.ServeBackground(ctx, func(d *diago.DialogServerSession) {
		defer close(ended)
		m, e := d.Answer(diago.AnswerOptions{})
		if e != nil {
			t.Error(e)
			return
		}
		line.bridge(ctx, m, "127.0.0.1", nil)
	}); e != nil {
		t.Fatal(e)
	}
	if e := pbx.ServeBackground(ctx, func(d *diago.DialogServerSession) {}); e != nil {
		t.Fatal(e)
	}
	d, m, e := pbx.Invite(ctx, sip.Uri{User: "1001", Host: "127.0.0.1", Port: 15065}, diago.InviteOptions{})
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	defer hangup(d)
	r, _ := m.AudioReader()
	w, _ := m.AudioWriter()
	received := make(chan []byte, 1)
	go func() { p := make([]byte, 1600); n, _ := r.Read(p); received <- p[:n] }()
	for i := 0; i < 10; i++ {
		line.capture <- bytes.Repeat([]byte{0, 16}, 320)
		if _, e = w.Write(bytes.Repeat([]byte{g711.EncodeAlawFrame(2000)}, 160)); e != nil {
			t.Fatal(e)
		}
	}
	select {
	case p := <-received:
		if len(p) != 160 || p[10] != g711.EncodeAlawFrame(4096) {
			t.Fatal("RTP from PCM", len(p))
		}
	case <-ctx.Done():
		t.Fatal("RTP timeout")
	}
	select {
	case p := <-line.play:
		if len(p) != 640 || p[23] != 7 {
			t.Fatal("PCM from RTP", len(p))
		}
	case <-ctx.Done():
		t.Fatal("PCM timeout")
	}

	keys, e := m.AudioWriterDTMF()
	if e != nil {
		t.Fatal(e)
	}
	for _, key := range "1#" {
		if e = keys.WriteDTMF(key); e != nil {
			t.Fatal(e)
		}
		select {
		case cmd := <-pressed:
			if cmd != "AT+VTS="+string(key) {
				t.Fatal(cmd)
			}
		case <-time.After(time.Second):
			t.Fatal("missing key", key)
		}
	}
	select {
	case cmd := <-pressed:
		t.Fatal("duplicate key", cmd)
	case <-time.After(180 * time.Millisecond):
	}
}

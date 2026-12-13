package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/emiago/diago"
	"github.com/emiago/sipgo"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNotify(t *testing.T) {
	f := Forward{Channel: "webhook", Enabled: true, URL: "https://sample.invalid/key", Token: "test-only"}
	saved, e := prepareForward(Forward{Channel: "webhook", Enabled: true}, f)
	if e != nil || saved.Token != f.Token {
		t.Fatal(e)
	}
	info, _ := json.Marshal(forwardingInfo(f))
	if strings.Contains(string(info), f.Token) || strings.Contains(string(info), f.URL) {
		t.Fatal("redaction")
	}
	n, e := prepareForward(Forward{Channel: "webhook", Enabled: true, URL: "https://other.invalid"}, f)
	if e != nil || n.Token != "" {
		t.Fatal("token reused")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["content"] != "测试\n\"中文\"" || body["from"] != "10000" || r.Header.Get("Authorization") != "Bearer test-only" || r.Header.Get("Idempotency-Key") != "abc" || r.Method != "POST" {
			t.Error("payload")
		}
		w.WriteHeader(202)
	}))
	defer srv.Close()
	f.URL = srv.URL
	if v := sendHook(srv.Client(), f, SMS{Content: "测试\n\"中文\"", Sender: "10000", Hash: "abc"}); !strings.Contains(v, "202") {
		t.Fatal(v)
	}
}
func TestIncomingRules(t *testing.T) {
	s := SIP{Route: "rules", Users: []Extension{{ID: "1001"}, {ID: "1002"}}, Rules: []Rule{{"13800000000", "1001"}, {"138*", "1002"}, {"*", "off"}}}
	if s.routeCheck() != nil || s.pick("+8613800000000") != "1001" || s.pick("13898765432") != "1002" || s.pick("13900000000") != "off" {
		t.Fatal("rule order")
	}
	s.Users = s.Users[:1]
	if s.routeCheck() == nil {
		t.Fatal("dangling rule")
	}
}
func TestFork(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::1"} {
		t.Run(ip, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			makeDG := func(port int, fn diago.ServeDialogFunc) *diago.Diago {
				ua, e := sipgo.NewUA(sipgo.WithUserAgent(fmt.Sprint(port)), sipgo.WithUserAgentHostname(ip))
				if e != nil {
					t.Fatal(e)
				}
				t.Cleanup(func() { ua.Close() })
				dg := diago.NewDiago(ua, diago.WithTransport(diago.Transport{Transport: "udp", BindHost: ip, BindPort: port}))
				if e = dg.ServeBackground(ctx, fn); e != nil {
					t.Fatal(e)
				}
				return dg
			}
			gw := makeDG(16060, func(d *diago.DialogServerSession) { d.Respond(486, "Busy", nil) })
			rings := make(chan bool, 3)
			ended := make(chan bool, 3)
			makeDG(16061, func(d *diago.DialogServerSession) {
				d.Ringing()
				rings <- true
				select {
				case <-d.Context().Done():
					ended <- true
				case <-ctx.Done():
				}
			})
			ack := make(chan bool, 2)
			makeDG(16062, func(d *diago.DialogServerSession) {
				d.Ringing()
				time.Sleep(180 * time.Millisecond)
				if _, e := d.Answer(diago.AnswerOptions{}); e != nil {
					t.Error(e)
					return
				}
				ack <- true
				select {
				case <-d.Context().Done():
				case <-ctx.Done():
				}
			})
			makeDG(16063, func(d *diago.DialogServerSession) { d.Respond(603, "Decline", nil) })
			reg := newRegistrar(SIP{}, Endpoint{IP: ip})
			set := func(id string, port int) {
				reg.mu.Lock()
				defer reg.mu.Unlock()
				addr := fmt.Sprintf("%s:%d", ip, port)
				if ip == "::1" {
					addr = "[::1]:" + fmt.Sprint(port)
				}
				reg.contacts[id] = binding{addr, time.Now().Add(time.Minute)}
			}
			set("1001", 16061)
			set("1002", 16062)
			w := fork(ctx, gw, reg, "all", "10086", false)
			if w.id != "1002" || w.d == nil {
				t.Fatal("no winner", w.id)
			}
			select {
			case <-ack:
			case <-ctx.Done():
				t.Fatal("missing remote ACK")
			}
			w.close()
			for _, ch := range []chan bool{rings, ended} {
				select {
				case <-ch:
				case <-ctx.Done():
					t.Fatal("ring or cancel missing")
				}
			}
			go func() {
				select {
				case <-rings:
					set("1001", 16062)
				case <-ctx.Done():
				}
			}()
			w = fork(ctx, gw, reg, "1001", "10086", false)
			if w.id != "1001" || w.d == nil {
				t.Fatal("missing re-ring")
			}
			select {
			case <-ack:
			case <-ctx.Done():
				t.Fatal("missing remote ACK")
			}
			w.close()
			set("1001", 16063)
			w = fork(ctx, gw, reg, "1001", "10086", true)
			if !w.declined {
				t.Fatal("decline not propagated")
			}
		})
	}
}

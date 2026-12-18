package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCallNotifyRepeatsUntilCanceled(t *testing.T) {
	type delivery struct {
		body map[string]string
		key  string
	}
	received := make(chan delivery, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if r.Method != "POST" || r.Header.Get("X-Test") != "phx" || json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(400)
			return
		}
		select {
		case received <- delivery{body, r.Header.Get("Idempotency-Key")}:
		default:
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	n := (CallNotify{URL: server.URL, Headers: "X-Test: phx"}).withDefaults()
	call := ringEvent{id: "one-call", direction: "inbound", from: "10086", to: "1002", start: time.Now()}
	done := make(chan struct{})
	go func() { defer close(done); repeatCallHook(ctx, server.Client(), n, call, 80*time.Millisecond) }()
	get := func() delivery {
		t.Helper()
		select {
		case d := <-received:
			return d
		case <-time.After(time.Second):
			t.Fatal("missing notification")
			return delivery{}
		}
	}
	first, second := get(), get()
	cancel()
	if first.key != "one-call-1" || second.key != "one-call-2" || first.body["id"] != second.body["id"] || first.body["event"] != "call.ringing" || first.body["to"] != "1002" {
		t.Fatalf("unexpected notifications: %+v %+v", first, second)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("ringing goroutine did not stop")
	}
	select {
	case d := <-received:
		t.Fatalf("unexpected extra delivery: %+v", d)
	default:
	}
}

func TestCallNotifyDiscardsTicksWhileRequestIsPending(t *testing.T) {
	started, canceled := make(chan struct{}, 8), make(chan struct{}, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-r.Context().Done():
			canceled <- struct{}{}
		case <-time.After(time.Second):
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	n := (CallNotify{URL: server.URL, Method: "GET"}).withDefaults()
	go repeatCallHook(ctx, server.Client(), n, ringEvent{id: "slow", start: time.Now()}, 20*time.Millisecond)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("missing initial delivery")
	}
	select {
	case <-started:
		t.Fatal("slow request overlapped")
	case <-time.After(100 * time.Millisecond):
	}
	cancel()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("active HTTP request was not canceled")
	}
}

func TestCallNotifyPreviewUsesDraft(t *testing.T) {
	r, e := handle(Request{Op: "previewCallNotify", CallNotify: CallNotify{Body: `"{event} {from} {to}"`}})
	if e != nil || r["body"] != `"call.test 1002 10086"` {
		t.Fatalf("preview: %v, %v", r, e)
	}
	_, e = handle(Request{Op: "previewCallNotify", CallNotify: CallNotify{Body: `"{text}"`}})
	if e == nil {
		t.Fatal("expected an unsupported variable error")
	}
}

func TestCallNotifyConditions(t *testing.T) {
	isolateCallHistory(t)
	oldCfg, oldSettings, oldClient := cfg, callNotifySettings.Load(), callHTTP
	defer func() { cfg = oldCfg; callNotifySettings.Store(oldSettings); callHTTP = oldClient }()
	n := (CallNotify{Enabled: true, URL: "https://example.com"}).withDefaults()
	for _, d := range []string{"inbound", "outbound", "internal"} {
		if !n.matches(ringEvent{direction: d, phase: "ringing"}) || n.matches(ringEvent{direction: d, phase: "ended"}) {
			t.Fatal("legacy behavior changed", d)
		}
	}
	n.Directions = []string{"inbound"}
	n.Events = []string{"answered", "ended", "missed", "blocked"}
	n.Body = `{"id":"{id}","phase":"{event}","to":"{to}","duration":"{duration}"}`
	if err := saveCallNotify(n); err != nil {
		t.Fatal(err)
	}
	var stored Config
	if load("settings", &stored) != nil || !stored.CallNotify.matches(ringEvent{direction: "inbound", phase: "missed"}) || stored.CallNotify.matches(ringEvent{direction: "outbound", phase: "ended"}) {
		t.Fatal("saved conditions")
	}
	for _, v := range [][]string{{}, {"unknown"}} {
		invalid := n
		invalid.Events = v
		if saveCallNotify(invalid) == nil {
			t.Fatal("accepted invalid conditions")
		}
	}
	got := make(chan map[string]string, 12)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if json.NewDecoder(r.Body).Decode(&body) == nil {
			got <- body
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	callHTTP = server.Client()
	n.URL = server.URL
	callNotifySettings.Store(&n)
	for _, dir := range []string{"呼出", "内线"} {
		c := newCall(dir, "1001", "1002")
		c.connected()
		c.finish()
		if c.pending != nil {
			<-c.pending
			t.Fatal("wrong direction")
		}
	}
	for _, phase := range []string{"ended", "missed", "blocked"} {
		c := newCall("来电", "", "10086")
		c.notification.target = "all"
		c.ringing(context.Background())()
		switch phase {
		case "ended":
			c.Extension = "1002"
			c.connected()
			c.Seconds -= 6
			c.mediaStatus([2]bool{true, true})
		case "blocked":
			c.blocked("规则不转接")
		}
		c.finish()
		select {
		case <-c.pending:
		case <-time.After(time.Second):
			t.Fatal("no delivery", phase)
		}
	}
	close(got)
	var id string
	for _, phase := range []string{"call.answered", "call.ended", "call.missed", "call.blocked"} {
		d := <-got
		if d["phase"] != phase {
			t.Fatalf("want %s got %v", phase, d)
		}
		if phase == "call.answered" {
			id = d["id"]
		}
		if phase == "call.ended" && (id == "" || d["id"] != id || d["to"] != "1002" || d["duration"] == "0") {
			t.Fatal(d)
		}
	}
	if len(got) != 0 {
		t.Fatal("unexpected extra events")
	}
}

func TestRingingDelayAndOnce(t *testing.T) {
	got := make(chan struct{}, 4)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got <- struct{}{}; w.WriteHeader(204) }))
	defer s.Close()
	n := (CallNotify{Delay: 1, Once: true, URL: s.URL}).withDefaults()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	repeatCallHook(ctx, s.Client(), n, ringEvent{start: time.Now()}, 10*time.Millisecond)
	if len(got) != 0 {
		t.Fatal("short call notified")
	}
	ctx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	repeatCallHook(ctx, s.Client(), n, ringEvent{start: time.Now().Add(-time.Second)}, 10*time.Millisecond)
	if len(got) != 1 {
		t.Fatal("expected exactly one delivery")
	}
}

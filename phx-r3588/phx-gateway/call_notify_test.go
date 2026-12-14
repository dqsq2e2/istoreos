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

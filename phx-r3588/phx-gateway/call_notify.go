package main

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const callNotifyBody = `{
  "event": "{event}",
  "id": "{id}",
  "direction": "{direction}",
  "from": "{from}",
  "to": "{to}",
  "time": "{time}",
  "elapsed": "{elapsed}"
}`

type CallNotify struct {
	Enabled                                    bool
	Interval                                   int
	URL, Method, Format, Body, Headers, Expect string
	Timeout                                    int
}

var callNotifySettings atomic.Pointer[CallNotify]
var callNotifyTesting atomic.Bool

func (n CallNotify) withDefaults() CallNotify {
	if n.Interval == 0 {
		n.Interval = 10
	}
	if n.Method == "" {
		n.Method = "POST"
	}
	if n.Format == "" {
		n.Format = "application/json"
	}
	if n.Timeout == 0 {
		n.Timeout = 5
	}
	return n
}

func (n CallNotify) hook() Forward {
	return Forward{Channel: "webhook", URL: n.URL, Method: n.Method, Format: n.Format, Body: n.Body, Headers: n.Headers, Expect: n.Expect, Timeout: n.Timeout}
}

type ringEvent struct {
	id, direction, from, to, number, extension, target string
	start                                              time.Time
}

func (c ringEvent) values(now time.Time, test bool) map[string]string {
	event := "call.ringing"
	if test {
		event = "call.test"
	}
	return map[string]string{"event": event, "id": c.id, "direction": c.direction, "from": c.from, "to": c.to, "number": c.number, "extension": c.extension, "target": c.target, "time": now.Format(time.RFC3339), "started": c.start.Format(time.RFC3339), "elapsed": strconv.FormatInt(int64(now.Sub(c.start)/time.Second), 10)}
}

func (n CallNotify) validate(sample map[string]string, requireURL bool) error {
	if n.Interval < 1 || n.Interval > 120 || n.Timeout < 1 || n.Timeout > 30 {
		return errors.New("通知间隔须为 1 至 120 秒，请求超时须为 1 至 30 秒")
	}
	if requireURL || n.URL != "" {
		if e := validateHookURL(n.URL); e != nil {
			return e
		}
	}
	f := n.hook()
	if _, e := requestHeaders(f); e != nil {
		return e
	}
	_, _, e := renderHook(f, sample, callNotifyBody)
	return e
}

func sampleRing(now time.Time) ringEvent {
	return ringEvent{id: "test-" + rand.Text(), direction: "outbound", from: "1002", to: "10086", number: "10086", extension: "1002", target: "10086", start: now}
}

func saveCallNotify(n CallNotify) error {
	n = n.withDefaults()
	now := time.Now()
	if e := n.validate(sampleRing(now).values(now, true), n.Enabled); e != nil {
		return e
	}
	next := cfg
	next.CallNotify = n
	if e := commit(next); e != nil {
		return e
	}
	callNotifySettings.Store(&n)
	return nil
}

func tryCallNotify(r Request) (reply, error) {
	n := r.CallNotify.withDefaults()
	now := time.Now()
	c := sampleRing(now)
	test := r.Op == "testCallNotify"
	if e := n.validate(c.values(now, true), test); e != nil {
		return nil, e
	}
	f := n.hook()
	endpoint, body, e := renderHook(f, c.values(now, true), callNotifyBody)
	if e != nil {
		return nil, e
	}
	if !test {
		return reply{"body": body}, nil
	}
	if !callNotifyTesting.CompareAndSwap(false, true) {
		return nil, errors.New("已有测试正在进行中")
	}
	defer callNotifyTesting.Store(false)
	result := sendRenderedHook(context.Background(), hookClient(), f, endpoint, body, c.id)
	return reply{"result": result, "success": strings.Contains(result, "已送达")}, nil
}

func notifyRinging(parent context.Context, event ringEvent) context.CancelFunc {
	n := callNotifySettings.Load()
	if n == nil || !n.Enabled {
		return func() {}
	}
	ctx, cancel := context.WithCancel(parent)
	event.start, event.id = time.Now(), rand.Text()
	go repeatCallHook(ctx, hookClient(), *n, event, time.Duration(n.Interval)*time.Second)
	return cancel
}

func repeatCallHook(ctx context.Context, client *http.Client, n CallNotify, event ringEvent, interval time.Duration) {
	f := n.hook()
	next := event.start
	for seq := 1; ctx.Err() == nil; seq++ {
		now := time.Now()
		endpoint, body, e := renderHook(f, event.values(now, false), callNotifyBody)
		if e != nil {
			return
		}
		sendRenderedHook(ctx, client, f, endpoint, body, event.id+"-"+strconv.Itoa(seq))
		// Skip intervals missed by a slow endpoint rather than queueing them.
		for now = time.Now(); !next.After(now); next = next.Add(interval) {
		}
		if !pause(ctx, time.Until(next)) {
			return
		}
	}
}

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"slices"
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

var callDirections = []string{"inbound", "outbound", "internal"}
var callEvents = []string{"ringing", "answered", "missed", "ended", "blocked"}

type CallNotify struct {
	Directions, Events                         []string
	Delay                                      int
	Once                                       bool
	Enabled                                    bool
	Interval                                   int
	URL, Method, Format, Body, Headers, Expect string
	Timeout                                    int
}

var callNotifySettings atomic.Pointer[CallNotify]
var callNotifyTesting atomic.Bool
var callHTTP = hookClient()

func (n CallNotify) withDefaults() CallNotify {
	// Old settings sent repeated ringing alerts for every call direction.
	if n.Directions == nil {
		n.Directions = slices.Clone(callDirections)
	}
	if n.Events == nil {
		n.Events = []string{"ringing"}
	}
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
	phase, result                                      string
	seconds                                            int64
	id, direction, from, to, number, extension, target string
	start                                              time.Time
}

func (c ringEvent) values(now time.Time, test bool) map[string]string {
	event := "call.ringing"
	if c.phase != "" {
		event = "call." + c.phase
	}
	if test {
		event = "call.test"
	}
	return map[string]string{"event": event, "result": c.result, "duration": strconv.FormatInt(c.seconds, 10), "id": c.id, "direction": c.direction, "from": c.from, "to": c.to, "number": c.number, "extension": c.extension, "target": c.target, "time": now.Format(time.RFC3339), "started": c.start.Format(time.RFC3339), "elapsed": strconv.FormatInt(int64(now.Sub(c.start)/time.Second), 10)}
}

func (n CallNotify) validate(sample map[string]string, requireURL bool) error {
	if len(n.Directions) == 0 || len(n.Events) == 0 {
		return errors.New("请至少选择一个呼叫方向和一个通知时机")
	}
	for _, d := range n.Directions {
		if !slices.Contains(callDirections, d) {
			return errors.New("呼叫方向无效")
		}
	}
	for _, v := range n.Events {
		if !slices.Contains(callEvents, v) {
			return errors.New("通知时机无效")
		}
	}
	if n.Delay < 0 || n.Delay > 120 {
		return errors.New("首次提醒延迟须为 0 至 120 秒")
	}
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
	if len(n.Directions) > 0 && !slices.Contains(n.Directions, c.direction) {
		c.direction = n.Directions[0]
		if c.direction == "inbound" {
			c.from, c.to, c.target = "10086", "1002", "1002"
		} else {
			c.to, c.number, c.target = "1001", "1001", "1001"
		}
	}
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
	result := sendRenderedHook(context.Background(), callHTTP, f, endpoint, body, c.id)
	return reply{"result": result, "success": strings.Contains(result, "已送达")}, nil
}

func (n *CallNotify) matches(event ringEvent) bool {
	return n != nil && n.Enabled && slices.Contains(n.Directions, event.direction) && slices.Contains(n.Events, event.phase)
}

func (c *callRecord) event(phase string) ringEvent {
	ev := c.notification
	ev.phase, ev.result = phase, c.Result
	if phase == "ended" {
		ev.seconds = c.Seconds
	}
	if ev.direction == "inbound" && c.Extension != "" {
		ev.extension, ev.to = c.Extension, c.Extension
	}
	return ev
}

func (c *callRecord) ringing(parent context.Context) context.CancelFunc {
	c.notification.start = time.Now()
	event := c.event("ringing")
	event.result = "振铃中"
	n := callNotifySettings.Load()
	if !n.matches(event) {
		return func() {}
	}
	ctx, cancel := context.WithCancel(parent)
	go func() {
		defer cancel()
		repeatCallHook(ctx, callHTTP, *n, event, time.Duration(n.Interval)*time.Second)
	}()
	return cancel
}

// A hangup cancels the SIP context. Deliver state changes independently,
// in order, without blocking call setup or holding a line open for HTTP.
func (c *callRecord) notify(phase string) {
	event := c.event(phase)
	n := callNotifySettings.Load()
	if !n.matches(event) {
		return
	}
	prev, done := c.pending, make(chan struct{})
	c.pending = done
	now := time.Now()
	go func() {
		defer close(done)
		if prev != nil {
			<-prev
		}
		if callNotifySettings.Load() != n {
			return
		}
		f := n.hook()
		endpoint, body, err := renderHook(f, event.values(now, false), callNotifyBody)
		if err == nil {
			sendRenderedHook(context.Background(), callHTTP, f, endpoint, body, event.id+"-"+phase)
		}
	}()
}

func repeatCallHook(ctx context.Context, client *http.Client, n CallNotify, event ringEvent, interval time.Duration) {
	f := n.hook()
	next := event.start.Add(time.Duration(n.Delay) * time.Second)
	if n.Delay > 0 && !pause(ctx, time.Until(next)) {
		return
	}
	for seq := 1; ctx.Err() == nil; seq++ {
		now := time.Now()
		endpoint, body, e := renderHook(f, event.values(now, false), callNotifyBody)
		if e != nil {
			return
		}
		sendRenderedHook(ctx, client, f, endpoint, body, event.id+"-"+strconv.Itoa(seq))
		if n.Once {
			return
		}
		// Skip intervals missed by a slow endpoint rather than queueing them.
		for now = time.Now(); !next.After(now); next = next.Add(interval) {
		}
		if !pause(ctx, time.Until(next)) {
			return
		}
	}
}

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHookTemplates(t *testing.T) {
	m := SMS{Sender: "+86123", Slot: 2, Timestamp: "2026-12-13 12:00", Content: "{from} \n\"你好\"&=+", Hash: "unique"}
	f := Forward{Channel: "webhook", Method: "POST", Device: "PHX", URL: "https://example.com/{kind}?msg={text}", Body: `{"text":"{text}","nested":["{sim} {time} {from} {device} {kind} {id}"]}`}
	endpoint, body, e := render(f, m)
	var obj struct {
		Text   string
		Nested []string
	}
	if e != nil || json.Unmarshal([]byte(body), &obj) != nil || obj.Text != m.Content || obj.Nested[0] != "SIM 1 2026-12-13 12:00 +86123 PHX sms unique" {
		t.Fatal(e, body)
	}
	u, e := url.Parse(endpoint)
	if e != nil || u.Query().Get("msg") != m.Content || u.Path != "/sms" {
		t.Fatal(endpoint)
	}
	f.Format = "application/x-www-form-urlencoded"
	f.Body = "phone={from}&message={text}"
	_, body, e = render(f, m)
	v, _ := url.ParseQuery(body)
	if e != nil || v.Get("message") != m.Content || v.Get("phone") != m.Sender {
		t.Fatal(body)
	}
	f.Format = "text/plain"
	f.Body = "{content}"
	_, body, e = render(f, m)
	if e != nil || body != m.Content {
		t.Fatal(body)
	}
	f.Method = "GET"
	_, body, e = render(f, m)
	if e != nil || body != "" {
		t.Fatal(body)
	}
	for _, b := range []string{`{bad}`, `{"x":"{bad}"}`, `{"x":{text}}`} {
		if _, _, e = render(Forward{Body: b}, m); e == nil {
			t.Fatal(b)
		}
	}
	for _, h := range []string{"Host: test", "Content-Type: test", "Foo: test\rbar", "A: 1\na: 2"} {
		if _, e = requestHeaders(Forward{Headers: h}); e == nil {
			t.Fatal(h)
		}
	}
}
func TestHookResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("X-PHX") != "ok" || r.Body != http.NoBody {
			t.Error("GET")
		}
		fmt.Fprint(w, `{"errcode":0,"ok":true}`)
	}))
	defer srv.Close()
	for _, e := range []string{"errcode=0", "ok=true", "errcode=2"} {
		result := sendHook(srv.Client(), Forward{Method: "GET", URL: srv.URL, Headers: "X-PHX: ok", Expect: e}, SMS{})
		if strings.Contains(result, "已送达") == (e == "errcode=2") {
			t.Fatal(result)
		}
	}
}
func TestProfiles(t *testing.T) {
	c := Config{Independent: true}
	c.profile(2).Enabled = true
	if !c.forwarding() || c.profile(1).Enabled || c.Forward.Enabled {
		t.Fatal(c)
	}
	f := Forward{BlockNumbers: "13800000000", BlockWords: "广告\n拦截"}
	if matches(SMS{Sender: "+8613800000000"}, f) || matches(SMS{Sender: "12345", Content: "新广告"}, f) || !matches(SMS{Sender: "12345", Content: "内容"}, f) {
		t.Fatal("filter")
	}
	if _, e := handle(Request{Op: "testForward", Forward: Forward{Channel: "sms"}}); e == nil {
		t.Fatal("sms")
	}
}
func TestSIMTraffic(t *testing.T) {
	var a, b Bucket
	p := Plan{Day: 31}
	now := time.Date(2028, 2, 28, 12, 0, 0, 0, time.UTC)
	if period(now, 31) != "2028-01-31" || period(now.AddDate(0, 0, 1), 31) != "2028-02-29" || period(now.AddDate(0, 0, 2), 31) != "2028-02-29" {
		t.Fatal("cycle")
	}
	a.update(now, p, "usb2", "x", 1, 100, 110, true)
	a.update(now, p, "usb2", "x", 1, 150, 160, false)
	b.update(now, p, "usb2", "x", 1, 150, 160, true)
	b.update(now, p, "usb2", "x", 1, 200, 200, false)
	a.update(now, p, "usb2", "x", 1, 200, 200, true)
	if a.Usage.RX != 50 || b.Usage.TX != 40 {
		t.Fatal(a, b)
	}
	a.Offset = 100
	a.update(now.AddDate(0, 0, 1), p, "usb2", "x", 1, 221, 225, false)
	if a.Offset != 0 || a.Usage.TX != 25 || a.Months["2028-02"].RX != 71 {
		t.Fatal(a)
	}
}

func TestInactiveSIM(t *testing.T) {
	now := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	b := Bucket{Usage: Usage{Period: period(now, 1)}, Offset: 1234}
	b.update(now, Plan{Day: 1}, "usb0", "boot", 1, 76543, 98765, false)
	if b.Offset != 1234 || b.Usage.RX+b.Usage.TX != 0 {
		t.Fatal(b)
	}
	c := Config{}
	if !c.reconfigure(2, 0, false) {
		t.Fatal("shared")
	}
	c.Independent = true
	if !c.reconfigure(2, 1, false) || c.reconfigure(2, 1, true) || !c.reconfigure(2, 2, true) {
		t.Fatal("independent")
	}
}

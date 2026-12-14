package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const defaultBody = `{
  "event": "{event}",
  "id": "{id}",
  "from": "{from}",
  "time": "{time}",
  "content": "{text}"
}`

var variable = regexp.MustCompile(`\{([a-zA-Z_][a-zA-Z0-9_]*)\}`)
var expectRE = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]{0,63}=(-?[0-9]{1,16}|true|false|null)$`)
var headerRE = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_` + "`" + `|~-]+$`)

func defaults(f *Forward) {
	if f.Method == "" {
		f.Method = "POST"
	}
	if f.Format == "" {
		f.Format = "application/json"
	}
	if f.Timeout == 0 {
		f.Timeout = 5
	}
	if f.Channel == "" {
		f.Channel = "sms"
	}
	if f.Lang == "" {
		f.Lang = "zh"
	}
}

// Presentation only. Stored messages, per-card policies and modem IDs stay unchanged.
func simLabel(slot int) string {
	if slot == 1 || slot == 2 {
		return fmt.Sprintf("SIM %d", 3-slot)
	}
	return "SIM"
}

func render(f Forward, m SMS) (string, string, error) {
	defaults(&f)
	kind := "sms"
	event := "sms.received"
	if m.Test {
		kind = "test"
		event = "sms.test"
	}
	values := map[string]string{"from": m.Sender, "text": m.Content, "content": m.Content, "time": m.Timestamp, "sim": simLabel(m.Slot), "device": f.Device, "kind": kind, "event": event, "id": m.Hash}
	return renderHook(f, values, defaultBody)
}

func renderHook(f Forward, values map[string]string, fallback string) (string, string, error) {
	defaults(&f)
	values["device"] = f.Device
	if values["device"] == "" {
		values["device"] = "PHX-R3588"
	}
	var problem error
	fill := func(template string, format string) string {
		return variable.ReplaceAllStringFunc(template, func(token string) string {
			v, ok := values[token[1:len(token)-1]]
			if !ok {
				problem = fmt.Errorf("不支持的变量 %s", token)
				return ""
			}
			switch format {
			case "application/json":
				b, _ := json.Marshal(v)
				return string(b[1 : len(b)-1])
			case "application/x-www-form-urlencoded", "url":
				return strings.ReplaceAll(url.QueryEscape(v), "+", "%20")
			}
			return v
		})
	}
	if f.Timeout < 1 || f.Timeout > 120 || f.Method != "GET" && f.Method != "POST" || len(f.Body) > 8192 || len(f.Headers) > 4096 || len(f.Device) > 160 || f.Expect != "" && !expectRE.MatchString(f.Expect) {
		return "", "", errors.New("检查请求方法、超时、模板大小和响应条件")
	}
	switch f.Format {
	case "text/plain", "application/json", "application/x-www-form-urlencoded":
	default:
		return "", "", errors.New("不支持该正文格式")
	}
	body := f.Body
	if f.Method == "GET" {
		body = ""
	} else {
		if strings.TrimSpace(body) == "" && f.Format == "application/json" {
			body = fallback
		}
		if f.Format == "application/json" && !json.Valid([]byte(body)) {
			return "", "", errors.New("正文必须是有效 JSON，变量请写在双引号内")
		}
		body = fill(body, f.Format)
		if f.Format == "application/json" && !json.Valid([]byte(body)) {
			return "", "", errors.New("渲染后的 JSON 无效")
		}
	}
	endpoint := fill(f.URL, "url")
	if f.Channel == "dingtalk" {
		u, e := url.Parse(endpoint)
		if e != nil || u.Scheme != "https" || u.Host != "oapi.dingtalk.com" || u.Path != "/robot/send" {
			return "", "", errors.New("请使用钉钉机器人 HTTPS 地址")
		}
		if f.Secret != "" {
			ts := fmt.Sprint(time.Now().UnixMilli())
			mac := hmac.New(sha256.New, []byte(f.Secret))
			mac.Write([]byte(ts + "\n" + f.Secret))
			q := u.Query()
			q.Set("timestamp", ts)
			q.Set("sign", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
			u.RawQuery = q.Encode()
			endpoint = u.String()
		}
	}
	if len(body) > 262144 || len(endpoint) > 16384 {
		return "", "", errors.New("替换变量后的请求过长")
	}
	return endpoint, body, problem
}
func requestHeaders(f Forward) (http.Header, error) {
	h := http.Header{}
	for _, line := range strings.Split(strings.ReplaceAll(f.Headers, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		k = http.CanonicalHeaderKey(k)
		v = strings.TrimSpace(v)
		if !ok || !headerRE.MatchString(k) || v == "" || strings.IndexFunc(v, func(r rune) bool { return r < 32 || r == 127 }) >= 0 || len(h) >= 16 || h.Get(k) != "" {
			return nil, errors.New("附加请求头格式错误、重复或超过 16 行")
		}
		switch k {
		case "Host", "Content-Length", "Content-Type", "Transfer-Encoding", "Connection", "Expect", "Idempotency-Key", "Trailer", "Upgrade", "Proxy-Authorization":
			return nil, errors.New("该请求头由系统管理")
		}
		h.Set(k, v)
	}
	if f.Token != "" {
		if h.Get("Authorization") != "" {
			return nil, errors.New("认证令牌和 Authorization 请求头只能填写一项")
		}
		h.Set("Authorization", "Bearer "+f.Token)
	}
	return h, nil
}
func sendHook(client *http.Client, f Forward, m SMS) string {
	defaults(&f)
	endpoint, body, e := render(f, m)
	if e != nil {
		return e.Error()
	}
	return sendRenderedHook(context.Background(), client, f, endpoint, body, m.Hash)
}

func sendRenderedHook(ctx context.Context, client *http.Client, f Forward, endpoint, body, id string) string {
	h, e := requestHeaders(f)
	if e != nil {
		return e.Error()
	}
	req, e := http.NewRequestWithContext(ctx, f.Method, endpoint, strings.NewReader(body))
	if e != nil {
		return "Webhook 地址无效"
	}
	req.Header = h
	if f.Method == "POST" {
		req.Header.Set("Content-Type", f.Format+"; charset=utf-8")
	}
	req.Header.Set("Idempotency-Key", id)
	c := *client
	c.Timeout = time.Duration(f.Timeout) * time.Second
	res, e := c.Do(req)
	if e != nil {
		return "Webhook 连接失败或超时"
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Sprintf("Webhook 失败 (%d)", res.StatusCode)
	}
	if f.Expect != "" {
		data, e := io.ReadAll(io.LimitReader(res.Body, 65537))
		var result map[string]json.RawMessage
		key, want, _ := strings.Cut(f.Expect, "=")
		if e != nil || len(data) > 65536 || json.Unmarshal(data, &result) != nil || string(result[key]) != want {
			return fmt.Sprintf("Webhook 响应条件不匹配 (%d)", res.StatusCode)
		}
	}
	return fmt.Sprintf("Webhook 已送达 (%d)", res.StatusCode)
}

type delivery struct {
	Time            int64
	Slot            int
	Channel, Result string
	Test            bool
}

var deliveries []delivery
var nextTest time.Time
var testID, testResult string

func recordDelivery(f Forward, m SMS, result string) {
	deliveries = append([]delivery{{time.Now().Unix(), m.Slot, f.Channel, result, m.Test}}, deliveries...)
	if len(deliveries) > 30 {
		deliveries = deliveries[:30]
	}
}
func (c *Config) profile(slot int) *Forward {
	if slot == 1 || slot == 2 {
		return &c.Slots[slot-1]
	}
	return &c.Forward
}
func (c *Config) forwarding() bool {
	if c.Independent {
		return c.Slots[0].Enabled || c.Slots[1].Enabled
	}
	return c.Forward.Enabled
}

var slotRE = regexp.MustCompile(`(?m)^\+GTDUALSIM:\s*([01]),`)

func modemSlot() int {
	v, e := at("AT+GTDUALSIM?")
	if e != nil {
		return 0
	}
	m := slotRE.FindStringSubmatch(v)
	if m == nil {
		return 0
	}
	if m[1] == "0" {
		return 1
	}
	return 2
}
func testSMS(f Forward, slot int) SMS {
	if slot == 0 {
		slot = liveSlot
		if slot == 0 {
			slot = 1
		}
	}
	text := map[string]string{"zh": "这是一条测试短信，包含\"引号\"。\n来自蜂窝语音网关。", "en": "Test SMS from the cellular gateway.", "tr": "Hücresel ağ geçidinden test mesajı."}[f.Lang]
	if text == "" {
		text = "测试短信"
	}
	return SMS{Sender: "10000", Content: text, Timestamp: time.Now().Format("2006-01-02 15:04:05"), Slot: slot, Test: true, Hash: fmt.Sprintf("test-%d", time.Now().UnixNano())}
}
func forwardAction(r Request) (reply, error) {
	if r.Slot < 0 || r.Slot > 2 {
		return nil, bad
	}
	c := cfg
	old := *c.profile(r.Slot)
	switch r.Op {
	case "forwardTestStatus":
		if r.Value == "" || r.Value != testID {
			return nil, errors.New("测试已结束，请查看最近投递记录")
		}
		if testResult == "" {
			return reply{"pending": testID}, nil
		}
		return reply{"result": testResult, "success": strings.Contains(testResult, "已送达")}, nil
	case "clearDeliveries":
		deliveries = nil
		forwardStatus = ""
		fallthrough
	case "forward":
		d := forwardingInfo(old)
		if r.Op == "forward" && r.IncludeHeaders {
			d["headers"] = old.Headers
		}
		d["independent"] = c.Independent
		d["history"] = deliveries
		d["activeSlot"] = liveSlot
		return d, nil
	}
	f := r.Forward
	defaults(&f)
	m := testSMS(f, r.Slot)
	if r.Op == "previewForward" {
		f.URL = ""
		if f.Channel == "dingtalk" {
			f.Channel = "webhook"
		}
		_, body, e := render(f, m)
		return reply{"body": body}, e
	}
	if r.Op == "testForward" {
		if f.Channel == "sms" {
			return nil, errors.New("测试仅支持网络渠道")
		}
		if f.Channel == "both" {
			f.Channel = "webhook"
		}
		f.Enabled = true
	}
	f, e := prepareForward(f, old)
	if e != nil {
		return nil, e
	}
	if r.Op == "testForward" {
		if testID != "" && testResult == "" {
			return nil, errors.New("已有测试正在进行中")
		}
		if time.Now().Before(nextTest) {
			return nil, errors.New("请间隔 5 秒再测试")
		}
		nextTest = time.Now().Add(5 * time.Second)
		testID = m.Hash
		testResult = ""
		go func() {
			result := deliverNetwork(f, m)
			mu.Lock()
			defer mu.Unlock()
			recordDelivery(f, m, result)
			testResult = result
		}()
		return reply{"pending": testID}, nil
	}
	*c.profile(r.Slot) = f
	c.Independent = r.Independent
	if c.forwarding() {
		if unavailable() {
			return nil, busy
		}
		slot := modemSlot()
		if slot == 0 {
			return nil, errors.New("无法确认接收短信的 SIM 卡")
		}
		liveSlot = slot
	}
	for slot := 1; slot <= 2; slot++ {
		if !c.reconfigure(slot, r.Slot, cfg.Independent) {
			continue
		}
		enabled := c.Forward.Enabled
		if c.Independent {
			enabled = c.profile(slot).Enabled
		}
		if slot == liveSlot && enabled {
			if err := baseline(slot); err != nil {
				return nil, err
			}
		} else {
			delete(seen, fmt.Sprintf("%d:ready", slot))
		}
	}
	if e = save("seen", seen); e != nil {
		return nil, e
	}
	if e = commit(c); e != nil {
		return nil, e
	}
	forwardStatus = ""
	return reply{"ok": true}, nil
}
func baseline(slot int) error {
	msgs, e := inbox()
	if e != nil {
		return e
	}
	prefix := fmt.Sprintf("%d:", slot)
	base := map[string]bool{}
	for k := range seen {
		if !strings.HasPrefix(k, prefix) {
			base[k] = true
		}
	}
	for _, m := range msgs {
		base[prefix+m.Hash] = true
	}
	base[prefix+"ready"] = true
	if e = save("seen", base); e == nil {
		seen = base
	}
	return e
}

// A shared change affects both SIMs. The inactive SIM takes its baseline when first selected.
func (c *Config) reconfigure(slot, edited int, wasIndependent bool) bool {
	return wasIndependent != c.Independent || !c.Independent || slot == edited
}

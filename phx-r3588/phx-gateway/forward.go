package main

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"io"
	"mime"
	"net/mail"
	"net/smtp"

	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The UI never receives the stored URL (which may itself include a token) or bearer token.
func forwardingInfo(f Forward) reply {
	defaults(&f)
	saved := f.URL != ""
	headers, secret, mailPass := f.Headers != "", f.Secret != "", f.MailPass != ""
	f.Headers = ""
	f.Secret = ""
	f.MailPass = ""
	token := f.Token != ""
	host := ""
	if u, e := url.Parse(f.URL); e == nil {
		host = u.Host
	}
	f.URL = ""
	f.Token = ""
	if f.Channel == "" {
		f.Channel = "sms"
	}
	return reply{"config": f, "hasHeaders": headers, "hasSecret": secret, "hasMailPass": mailPass, "defaultBody": defaultBody, "hasURL": saved, "hasToken": token, "host": host, "status": forwardStatus}
}
func prepareForward(f, old Forward) (Forward, error) {
	defaults(&f)
	switch f.Channel {
	case "webhook", "sms", "both", "dingtalk", "smtp":
	default:
		return f, bad
	}
	if f.Clear {
		f.URL = ""
		f.Token = ""
		f.Secret = ""
		f.Headers = ""
	} else if f.URL == "" || f.URL == old.URL {
		f.URL = old.URL
		if f.Token == "" && !f.ClearToken {
			f.Token = old.Token
		}
		if f.Secret == "" && !f.ClearSecret {
			f.Secret = old.Secret
		}
		if f.Headers == "" && !f.ClearHeaders {
			f.Headers = old.Headers
		}
	}
	if f.ClearMail {
		f.MailPass = ""
	} else if f.MailHost == old.MailHost && f.MailFrom == old.MailFrom && f.MailPass == "" {
		f.MailPass = old.MailPass
	}
	f.Clear = false
	f.ClearToken = false
	f.ClearSecret = false
	f.ClearMail = false
	f.ClearHeaders = false
	if len(f.Secret) > 1024 || len(f.MailPass) > 1024 || len(strings.Fields(f.BlockNumbers)) > 64 || len(strings.Split(strings.TrimSpace(f.BlockWords), "\n")) > 32 || len(f.BlockWords) > 4096 {
		return f, errors.New("检查密钥长度或黑名单条数")
	}
	for _, n := range strings.Fields(f.BlockNumbers) {
		if !phone.MatchString(n) {
			return f, errors.New("号码黑名单中存在无效号码")
		}
	}
	if f.Timeout < 1 || f.Timeout > 120 {
		return f, errors.New("请求超时应为 1 至 120 秒")
	}
	if f.Channel == "smtp" && f.Enabled {
		if f.MailPort != 465 && f.MailPort != 587 || f.MailPass == "" || f.MailHost == "" || strings.ContainsAny(f.MailHost, " :/\r\n") {
			return f, errors.New("请检查 SMTP 配置")
		}
		for _, v := range []string{f.MailFrom, f.MailTo} {
			a, e := mail.ParseAddress(v)
			if e != nil || a.Address != v || strings.ContainsAny(v, "\r\n") {
				return f, errors.New("请检查邮箱地址")
			}
		}
	}
	if len(f.URL) > 2048 || len(f.Token) > 1024 || strings.ContainsAny(f.Token, "\r\n") || len(f.Keyword) > 180 {
		return f, bad
	}
	if f.Enabled && f.Sender != "" && !phone.MatchString(f.Sender) {
		return f, errors.New("请检查来源号码")
	}
	if f.Enabled && (f.Channel == "sms" || f.Channel == "both") {
		targets := strings.Fields(f.Target)
		if len(targets) < 1 || len(targets) > 3 {
			return f, errors.New("请填写 1 至 3 个转发号码")
		}
		seen := map[string]bool{}
		for _, n := range targets {
			if !phone.MatchString(n) || seen[normalize(n)] {
				return f, errors.New("请检查重复或无效的转发号码")
			}
			seen[normalize(n)] = true
		}
	}
	if f.Channel != "sms" && f.Channel != "smtp" {
		if _, e := requestHeaders(f); e != nil {
			return f, e
		}
		if _, _, e := render(f, testSMS(f, 1)); e != nil {
			return f, e
		}
	}
	if f.Enabled && f.Channel != "sms" && f.Channel != "smtp" || f.URL != "" {
		return f, validateHookURL(f.URL)
	}
	return f, nil
}

func validateHookURL(raw string) error {
	u, e := url.Parse(raw)
	if e != nil || len(raw) > 2048 || u.Hostname() == "" || strings.ContainsAny(u.Host, "{}") || strings.ContainsAny(raw, "\r\n ") || u.User != nil || u.Fragment != "" || !(u.Scheme == "https" || u.Scheme == "http") {
		return errors.New("请输入 HTTPS 地址或内网 HTTP 地址")
	}
	if u.Scheme == "http" && !net.ParseIP(u.Hostname()).IsPrivate() {
		return errors.New("HTTP 仅支持内网 IP，其他地址请使用 HTTPS")
	}
	return nil
}
func hookClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, e := net.SplitHostPort(address)
		if e != nil {
			return nil, e
		}
		ips, e := net.DefaultResolver.LookupIPAddr(ctx, host)
		if e != nil {
			return nil, e
		}
		for _, ip := range ips {
			if !ip.IP.IsGlobalUnicast() || ip.IP.IsLoopback() || ip.IP.IsLinkLocalUnicast() {
				continue
			}
			conn, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
			if err == nil {
				return conn, nil
			}
		}
		return nil, errors.New("目标不可达")
	}}}
}
func deliverNetwork(f Forward, m SMS) string {
	if f.Channel != "smtp" {
		return sendHook(hookClient(), f, m)
	}
	if sendMail(f, m) != nil {
		return "邮件发送失败，请检查服务器、证书和授权码"
	}
	return "邮件已送达服务器"
}
func sendMail(f Forward, m SMS) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(f.Timeout)*time.Second)
	defer cancel()
	dial := hookClient().Transport.(*http.Transport).DialContext
	conn, e := dial(ctx, "tcp", net.JoinHostPort(f.MailHost, fmt.Sprint(f.MailPort)))
	if e != nil {
		return e
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	conn.SetDeadline(deadline)
	secure := &tls.Config{ServerName: f.MailHost, MinVersion: tls.VersionTLS12}
	if f.MailPort == 465 {
		conn = tls.Client(conn, secure)
	}
	client, e := smtp.NewClient(conn, f.MailHost)
	if e != nil {
		return e
	}
	defer client.Close()
	if f.MailPort == 587 {
		if e = client.StartTLS(secure); e != nil {
			return e
		}
	}
	if e = client.Auth(smtp.PlainAuth("", f.MailFrom, f.MailPass, f.MailHost)); e != nil {
		return e
	}
	if e = client.Mail(f.MailFrom); e != nil {
		return e
	}
	if e = client.Rcpt(f.MailTo); e != nil {
		return e
	}
	w, e := client.Data()
	if e != nil {
		return e
	}
	title := map[string]string{"zh": "短信", "en": "SMS", "tr": "SMS"}[f.Lang] + " " + m.Sender
	body := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("%s\n%s · %s · %s", m.Content, m.Timestamp, simLabel(m.Slot), f.Device)))
	_, e = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n", f.MailFrom, f.MailTo, mime.BEncoding.Encode("utf-8", title))
	if e != nil {
		return e
	}
	for len(body) > 0 {
		n := min(len(body), 76)
		if _, e = io.WriteString(w, body[:n]+"\r\n"); e != nil {
			return e
		}
		body = body[n:]
	}
	return w.Close()
}
func deliverLocked(f Forward, m SMS) string {
	var result []string
	if f.Channel == "sms" || f.Channel == "both" || f.Channel == "" {
		for _, num := range strings.Fields(f.Target) {
			if transmit(num, "[PHX] "+m.Sender+"\n"+m.Content) != nil {
				result = append(result, "短信发送失败")
			} else {
				result = append(result, "短信已发送")
			}
		}
	}
	if f.Channel != "sms" && f.Channel != "" {
		mu.Unlock()
		defer mu.Lock()
		result = append(result, deliverNetwork(f, m))
	}
	return strings.Join(result, " · ")
}

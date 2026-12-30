package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/emiago/diago"
	"github.com/emiago/diago/media"
	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const stage = "/tmp/phx-j46-bench"

type SIP struct {
	DialTimeout                                   int
	Policy, Deny                                  string
	Mode, Gateway, Trusted, Route, Target, Reject string
	Users                                         []Extension
	Rules                                         []Rule
	Timeout                                       int
	Enabled                                       bool
	Host, User, Password, Extension, Allow        string
	Port                                          int
}

var active, registered atomic.Bool
var registration, lineStatus atomic.Value
var cancelSip context.CancelFunc
var sipDone chan struct{}
var sipWake = make(chan struct{}, 1)
var account = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,48}$`)

func (s SIP) route() (string, string, error) {
	ep, e := s.endpoint()
	if e != nil {
		return "", "", e
	}
	if s.Mode == "local" {
		return ep.IP, ep.Device, nil
	}
	ip := net.ParseIP(s.Host)
	if ip == nil || !ip.IsGlobalUnicast() || ip.Equal(net.ParseIP(ep.IP)) || (ip.To4() == nil) != (net.ParseIP(ep.IP).To4() == nil) || s.Port < 1 || s.Port > 65535 || !account.MatchString(s.User) || s.Password == "" || len(s.Password) > 128 || s.Extension != "" && !account.MatchString(s.Extension) {
		return "", "", errors.New("请检查服务器 IP、端口、账号和网关地址族")
	}
	return ep.IP, ep.Device, nil
}
func sipStatus(s SIP, page int) reply {
	s.Users = append([]Extension{}, s.Users...)
	for i := range s.Users {
		s.Users[i].Password = ""
	}
	saved := s.Password != ""
	s.Password = ""
	_, e := os.Stat(stage + "/line.enabled")
	rows, current, pages, warning := recentCalls(page)
	return reply{
		"history": rows, "historyPage": current, "historyPages": pages, "historyWarning": warning,
		"endpoints": endpoints(), "online": server.Load().snapshot(), "config": s, "hasPassword": saved,
		"registration": registration.Load(), "line": lineStatus.Load(), "profile": e == nil, "busy": active.Load(),
	}
}
func configure(s SIP) error {
	if unavailable() {
		return busy
	}
	if e := s.prepare(cfg.SIP); e != nil {
		return e
	}
	if s.Password == "" && s.User == cfg.SIP.User && s.Host == cfg.SIP.Host && s.Port == cfg.SIP.Port {
		s.Password = cfg.SIP.Password
	}
	if s.Enabled && simPresence(simState.Load()) != simAbsent {
		if _, _, e := s.route(); e != nil {
			return e
		}
	}
	c := cfg
	c.SIP = s
	if e := commit(c); e != nil {
		return e
	}
	stopSip()
	syncSip()
	return nil
}
func wakeSip() {
	select {
	case sipWake <- struct{}{}:
	default:
	}
}
func syncSip() {
	if !cfg.SIP.Enabled {
		stopSip()
		lineStatus.Store("空闲")
		registration.Store("未启用")
		registered.Store(false)
		return
	}
	if time.Now().Before(switchUntil) {
		if !active.Load() {
			stopSip()
			lineStatus.Store("空闲")
			registration.Store("切卡中，已暂停")
			registered.Store(false)
		}
		return
	}
	if simPresence(simState.Load()) == simAbsent {
		if !active.Load() {
			stopSip()
			lineStatus.Store("空闲")
			registration.Store("无 SIM 卡，已暂停")
			registered.Store(false)
		}
		return
	}
	if cancelSip == nil {
		startSip(cfg.SIP)
	} else if !registered.Load() {
		wakeSip()
	}
}
func stopSip() {
	if cancelSip != nil {
		cancelSip()
		<-sipDone
		cancelSip = nil
	}
}
func startSip(s SIP) {
	lineStatus.Store("空闲")
	registration.Store("未启用")
	registered.Store(false)
	if !s.Enabled {
		return
	}
	registration.Store("正在启动")
	ctx, cancel := context.WithCancel(context.Background())
	cancelSip = cancel
	sipDone = make(chan struct{})
	go func() {
		defer close(sipDone)
		backoff := 5 * time.Second
		for ctx.Err() == nil {
			bind, dev, e := s.route()
			if e == nil {
				backoff = 5 * time.Second
				e = runSip(ctx, s, bind, dev)
			}
			registered.Store(false)
			if ctx.Err() != nil {
				return
			}
			if e != nil {
				registration.Store("等待接口就绪")
			}
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-sipWake:
				timer.Stop()
				backoff = 5 * time.Second
			case <-timer.C:
				backoff = min(backoff*2, 60*time.Second)
			}
		}
	}()
}

func firewall(bind, dev, source string) (func(), error) {
	family := "ip"
	if net.ParseIP(bind).To4() == nil {
		family = "ip6"
	}
	rule := fmt.Sprintf(`insert rule inet fw4 input_wan iifname "%s" %s saddr %s %s daddr %s udp dport { 5062, 24600-24639 } accept comment "phx-sip"`, dev, family, source, family, bind)
	cleanup := func() {
		out, _ := shell(2, "nft", "-a", "list", "chain", "inet", "fw4", "input_wan")
		for _, m := range regexp.MustCompile(`comment "phx-sip" # handle (\d+)`).FindAllStringSubmatch(out, -1) {
			shell(2, "nft", "delete", "rule", "inet", "fw4", "input_wan", "handle", m[1])
		}
	}
	cleanup()
	_, e := shell(3, "nft", rule)
	return cleanup, e
}
func runSip(parent context.Context, s SIP, bind, dev string) error {
	ep := Endpoint{IP: bind, Device: dev}
	if s.Mode == "local" {
		var e error
		ep, e = s.endpoint()
		if e != nil {
			return e
		}
	}
	return serveSip(parent, s, ep)
}
func serveSip(parent context.Context, s SIP, ep Endpoint) error {
	bind, dev := ep.IP, ep.Device
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	local := s.Mode == "local"
	wan := dev != "lo" && wanZone(s.Gateway)
	source := s.Host
	name := s.User
	host := s.Host
	var reg *registrar
	if local {
		source = ep.Subnet
		name = "PHX"
		host = bind
		reg = newRegistrar(s, ep)
		server.Store(reg)
		defer server.Store(nil)
	}
	if wan {
		cleanup, e := firewall(bind, dev, source)
		if e != nil {
			return e
		}
		defer cleanup()
	}
	ua, e := sipgo.NewUA(sipgo.WithUserAgent(name), sipgo.WithUserAgentHostname(host))
	if e != nil {
		return e
	}
	defer ua.Close()
	srv, e := sipgo.NewServer(ua)
	if e != nil {
		return e
	}
	opts := []diago.DiagoOption{diago.WithServer(srv), diago.WithTransport(diago.Transport{Transport: "udp", BindHost: bind, BindPort: 5062, RewriteContact: local}), diago.WithMediaConfig(diago.MediaConfig{Codecs: []media.Codec{media.CodecAudioAlaw, media.CodecAudioUlaw, media.CodecTelephoneEvent8000}})}
	if local {
		srv.OnRegister(reg.register)
		opts = append(opts, diago.WithServerRequestMiddleware(func(next sipgo.RequestHandler) sipgo.RequestHandler {
			return func(req *sip.Request, tx sip.ServerTransaction) {
				if req.Method == sip.INVITE {
					if req.From() == nil || req.To() == nil {
						answer(req, tx, 400, "Bad Request")
						return
					}
					if _, ok := req.To().Params.Get("tag"); !ok {
						user := req.From().Address.User
						if !reg.auth(req, tx, user) {
							return
						}
						if reg.snapshot()[user] != req.Source() {
							answer(req, tx, 403, "Forbidden")
							return
						}
					}
				}
				next(req, tx)
			}
		}))
	}
	dg := diago.NewDiago(ua, opts...)
	var calls sync.WaitGroup
	var gate sync.Mutex
	closing := false
	if e = dg.ServeBackground(ctx, func(d *diago.DialogServerSession) {
		gate.Lock()
		if closing {
			gate.Unlock()
			return
		}
		calls.Add(1)
		gate.Unlock()
		defer calls.Done()
		num := d.ToUser()
		if local {
			num = d.InviteRequest.Recipient.User
		}
		if !registered.Load() || ctx.Err() != nil || (!local && d.InviteRequest.Source() != net.JoinHostPort(s.Host, strconv.Itoa(s.Port))) {
			d.Respond(403, "Forbidden", nil)
			return
		}
		from := ""
		if local {
			from = d.InviteRequest.From().Address.User
			if reg.snapshot()[from] != d.InviteRequest.Source() {
				d.Respond(403, "Forbidden", nil)
				return
			}
		}
		kind, reason := s.decide(from, num)
		dir := "呼出"
		if kind == "block" && local {
			for _, u := range s.Users {
				if u.ID == num {
					dir = "内线"
					break
				}
			}
		}
		if kind == "internal" {
			dir = "内线"
		}
		rec := newCall(dir, from, num)
		if !local {
			rec.notification.from = d.FromUser()
			rec.notification.extension = rec.notification.from
		}
		defer rec.finish()
		if kind == "block" {
			rec.blocked(reason)
			d.Respond(403, "Forbidden", nil)
			return
		}
		if kind == "internal" {
			internalCall(ctx, dg, reg, d, from, num, s.Timeout, rec)
			return
		}
		if !reserve() {
			rec.Result = "线路忙"
			d.Respond(486, "Busy Here", nil)
			return
		}
		defer active.Store(false)
		d.Ringing()
		lineStatus.Store("蜂窝呼出中")
		callCtx, end := context.WithTimeout(ctx, time.Hour)
		defer end()
		stop := context.AfterFunc(d.Context(), end)
		defer stop()
		line, err := openLine(callCtx, "", num, s.DialTimeout, func() context.CancelFunc {
			return rec.ringing(callCtx)
		})
		if err != nil {
			rec.Result = err.Error()
			lineStatus.Store("空闲")
			d.Respond(480, "Temporarily Unavailable", nil)
			return
		}
		defer line.close()
		med, err := d.Answer(diago.AnswerOptions{})
		if err != nil {
			return
		}
		defer hangup(d)
		rec.connected()
		peer, _, _ := net.SplitHostPort(d.InviteRequest.Source())
		line.bridge(callCtx, med, peer, rec)
	}); e != nil {
		return e
	}
	defer func() { gate.Lock(); closing = true; gate.Unlock(); cancel(); calls.Wait() }()
	if dev != "lo" {
		calls.Add(1)
		go func() {
			defer calls.Done()
			for pause(ctx, 8*time.Second) {
				if active.Load() {
					continue
				}
				ep, err := s.endpoint()
				if err != nil || ep.IP != bind || ep.Device != dev || local && ep.Subnet != source {
					cancel()
					return
				}
				if wan {
					rules, e := shell(2, "nft", "list", "chain", "inet", "fw4", "input_wan")
					if e == nil && !strings.Contains(rules, `comment "phx-sip"`) {
						if _, e = firewall(bind, dev, source); e != nil {
							cancel()
							return
						}
					}
				}
			}
		}()
	}
	if local {
		registered.Store(true)
		registration.Store("监听中")
		defer registered.Store(false)
		if s.Route != "off" {
			calls.Add(1)
			go func() { defer calls.Done(); watchLocal(ctx, dg, s, reg) }()
		}
		<-ctx.Done()
		return ctx.Err()
	}
	dest := sip.Uri{User: s.User, Host: sipHost(s.Host), Port: s.Port}
	trans, e := dg.RegisterTransaction(ctx, dest, diago.RegisterOptions{Username: s.User, Password: s.Password, Expiry: 180 * time.Second})
	if e != nil {
		return e
	}
	registration.Store("注册中")
	if e = trans.Register(ctx); e != nil {
		return e
	}
	registered.Store(true)
	registration.Store("已注册")
	defer registered.Store(false)
	if s.Extension != "" {
		calls.Add(1)
		go func() { defer calls.Done(); watch(ctx, dg, s) }()
	}
	e = trans.QualifyLoop(ctx)
	registered.Store(false)
	cancel()
	bye, done := context.WithTimeout(context.Background(), 2*time.Second)
	defer done()
	trans.Unregister(bye)
	return e
}
func reserve() bool {
	if !mu.TryLock() {
		return false
	}
	defer mu.Unlock()
	return !unavailable() && registered.Load() && active.CompareAndSwap(false, true)
}
func hangup(d interface{ Hangup(context.Context) error }) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	d.Hangup(ctx)
}
func watch(ctx context.Context, dg *diago.Diago, s SIP) {
	var last string
	for pause(ctx, time.Second) {
		if active.Load() || !registered.Load() || simPresence(simState.Load()) == simAbsent {
			continue
		}
		call, e := current()
		if e != nil {
			continue
		}
		if call.id == "" {
			last = ""
			continue
		}
		if call.state != "4" || call.dir != "1" || last == call.id+call.number || !reserve() {
			continue
		}
		last = call.id + call.number
		func() {
			defer active.Store(false)
			lineStatus.Store("分机振铃中")
			defer lineStatus.Store("空闲")
			ring, cancel := context.WithTimeout(ctx, 38*time.Second)
			defer cancel()
			rec := newCall("来电", s.Extension, call.number)
			rec.Result = "未接来电"
			defer rec.finish()
			rec.ringing(ring)
			go func() {
				for pause(ring, time.Second) {
					c, e := current()
					if e == nil && (c != call) {
						cancel()
						return
					}
				}
			}()
			d, med, e := dg.Invite(ring, sip.Uri{User: s.Extension, Host: sipHost(s.Host), Port: s.Port}, diago.InviteOptions{Username: s.User, Password: s.Password})
			cancel()
			if e != nil {
				return
			}
			defer d.Close()
			defer hangup(d)
			callCtx, end := context.WithTimeout(ctx, time.Hour)
			defer end()
			stop := context.AfterFunc(d.Context(), end)
			defer stop()
			line, e := openLine(callCtx, call.id, call.number, 0, nil)
			if e != nil {
				rec.Result = e.Error()
				return
			}
			rec.connected()
			defer line.close()
			line.bridge(callCtx, med, s.Host, rec)
		}()
	}
}
func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

type clcc struct{ id, dir, state, number string }

var callRE = regexp.MustCompile(`(?m)^\+CLCC:\s*(\d+),([01]),(\d),0,0(?:,"([^"\n]*)")?`)

func current() (clcc, error) {
	v, e := at("AT+CLCC")
	if e != nil {
		return clcc{}, e
	}
	if !strings.Contains(v, "+CLCC:") {
		return clcc{}, nil
	}
	m := callRE.FindStringSubmatch(v)
	if m == nil || strings.Count(v, "+CLCC:") != 1 {
		return clcc{}, busy
	}
	return clcc{m[1], m[2], m[3], m[4]}, nil
}

func init() { media.RTPPortStart = 24600; media.RTPPortEnd = 24639 }

// sipgo uses Host verbatim for destination host:port, including IPv6 brackets.
func sipHost(ip string) string {
	if strings.Contains(ip, ":") {
		return "[" + ip + "]"
	}
	return ip
}

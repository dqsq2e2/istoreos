package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type reply map[string]any
type Request struct {
	Previous, Confirm             string
	Radio                         RadioPlan
	Cell                          CellTarget
	Force                         bool
	Plan                          Plan
	Calibration                   *float64
	Slot                          int
	Independent                   bool
	IncludeHeaders                bool
	Op, Value, Number, Text, Hash string
	Index, Day, Quota             int
	Forward                       Forward
	SIP                           SIP
	CallNotify                    CallNotify
}
type Forward struct {
	Method, Format, Body, Headers, Expect, Device, Lang, Secret, BlockNumbers, BlockWords string
	MailHost, MailFrom, MailTo, MailPass                                                  string
	MailPort, Timeout                                                                     int
	ClearHeaders, ClearSecret, ClearMail                                                  bool
	Enabled                                                                               bool
	Target, Sender, Keyword                                                               string
	Channel, URL, Token                                                                   string
	Clear, ClearToken                                                                     bool
}
type Config struct {
	Radios      [2]RadioPlan
	Plans       [2]Plan
	Independent bool
	Slots       [2]Forward
	Day, Quota  int
	Forward     Forward
	SIP         SIP
	CallNotify  CallNotify
}
type SMS struct {
	Slot      int    `json:"-"`
	Test      bool   `json:"-"`
	Index     int    `json:"index"`
	Sender    string `json:"sender"`
	Timestamp string `json:"timestamp"`
	Content   string `json:"content"`
	Hash      string `json:"hash"`
}
type Usage struct {
	Period, Boot, Device   string
	RX, TX, LastRX, LastTX uint64
	Ifindex, Since         int64
}

var cfg = Config{Day: 1, SIP: SIP{Port: 5060, Mode: "local", Gateway: "lan:4", Route: "all", Timeout: 38, Reject: "single"}}
var mu sync.Mutex
var dir string

var liveSlot int
var forwardStatus string
var seen = map[string]bool{}
var bad = errors.New("参数不正确")
var busy = errors.New("通话中或端口繁忙，请稍后重试")
var phone = regexp.MustCompile(`^\+?[0-9]{3,15}$`)
var modes = map[string]bool{"2": true, "3": true, "4": true, "10": true, "14": true, "16": true, "20": true}
var queries = strings.Fields("AT AT+CGMI AT+CGMM AT+CGMR AT+GTDUALSIM? AT+CPIN? AT+CEREG? AT+C5GREG? AT+COPS? AT+CIREG? AT+CAVIMS? AT+CSQ AT+CESQ AT+CFUN? AT+GTRAT? AT+GTRAT=? AT+GTACT? AT+GTACT=? AT+GTCELLLOCK? AT+GTCELLLOCK=? AT+GTCCINFO? AT+CGCONTRDP AT+GTRNDIS? AT+GTUSBMODE? AT+CPMS? AT+CMODE? AT+DEBUGLOOP?")

func load(name string, obj any) error {
	b, e := os.ReadFile(dir + "/" + name)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	return json.Unmarshal(b, obj)
}
func save(name string, obj any) error {
	return saveState(name, obj, false)
}
func saveState(name string, obj any, durable bool) error {
	b, e := json.Marshal(obj)
	if e != nil {
		return e
	}
	tmp, e := os.CreateTemp(dir, name+".new-*")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(b)
	if e == nil && durable {
		e = tmp.Sync()
	}
	closeErr := tmp.Close()
	if e = errors.Join(e, closeErr); e != nil {
		return e
	}
	if e = os.Rename(tmp.Name(), dir+"/"+name); e != nil {
		return e
	}
	if durable {
		parent, err := os.Open(dir)
		if err == nil {
			err = parent.Sync()
			parent.Close()
		}
		if err != nil {
			log.Printf("sync state directory: %v", err)
		}
	}
	return nil
}
func commit(next Config) error {
	if e := save("settings", next); e != nil {
		return e
	}
	cfg = next
	return nil
}
func shell(seconds int, cmd string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(seconds)*time.Second)
	defer cancel()
	b, e := exec.CommandContext(ctx, cmd, args...).Output()
	if ctx.Err() != nil {
		return "", errors.New("设备响应超时")
	}
	return strings.TrimSpace(strings.ReplaceAll(string(b), "\r", "")), e
}
func lock(path string) (*os.File, error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, busy
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, busy
	}
	return f, nil
}
func tool(args ...string) (string, error) {
	f, e := lock("/var/lock/qmodem-at-_dev_ttyUSB1.lock")
	for attempt := 0; e != nil && attempt < 25; attempt++ {
		time.Sleep(60 * time.Millisecond)
		f, e = lock("/var/lock/qmodem-at-_dev_ttyUSB1.lock")
	}
	if e != nil {
		return "", e
	}
	defer f.Close()
	return shell(14, "sms_tool", append([]string{"-d", "/dev/phx-fm650-diag"}, args...)...)
}

var at = func(cmd string) (string, error) {
	out, e := tool("-D", "at", cmd)
	if e != nil || !(out == "OK" || strings.HasSuffix(out, "\nOK")) {
		return "", errors.New("模组未确认操作，请检查端口和注册状态")
	}
	return out, nil
}

func inbox() ([]SMS, error) {
	s, e := tool("-j", "-s", "SM", "recv")
	var box struct{ Msg []SMS }
	if e != nil || json.Unmarshal([]byte(s), &box) != nil || box.Msg == nil {
		return nil, errors.New("无法读取 SIM 短信，请检查 SIM 卡或稍后重试")
	}
	for i, m := range box.Msg {
		b, _ := json.Marshal(m)
		box.Msg[i].Hash = fmt.Sprintf("%x", sha256.Sum256(b))
	}
	return box.Msg, nil
}
func transmit(n, text string) error {
	if !phone.MatchString(n) || strings.TrimSpace(text) == "" || strings.ContainsRune(text, 0) || len([]rune(text)) > 300 {
		return bad
	}
	for _, r := range text {
		if r > 65535 {
			return errors.New("暂不支持表情等扩展字符")
		}
	}
	s, e := tool("send", n, text)
	if e != nil || !strings.Contains(s, "sent successfully") {
		return errors.New("发送未获确认，重试前请核对")
	}
	return nil
}
func normalize(s string) string {
	if strings.HasPrefix(s, "+86") {
		return s[3:]
	}
	if len(s) == 13 && strings.HasPrefix(s, "86") {
		return s[2:]
	}
	return s
}
func matches(m SMS, f Forward) bool {
	blocked := f.BlockNumbers
	if f.Channel == "sms" || f.Channel == "both" || f.Channel == "" {
		blocked += " " + f.Target
	}
	for _, n := range strings.Fields(blocked) {
		if normalize(n) == normalize(m.Sender) {
			return false
		}
	}
	for _, word := range strings.Split(f.BlockWords, "\n") {
		if w := strings.TrimSpace(word); w != "" && strings.Contains(m.Content, w) {
			return false
		}
	}
	return m.Sender != "" && (f.Sender == "" || normalize(m.Sender) == normalize(f.Sender)) && strings.Contains(m.Content, f.Keyword) && !strings.Contains(m.Content, "[PHX]")
}
func forward() {
	mu.Lock()
	defer mu.Unlock()
	if !cfg.forwarding() || unavailable() || simPresence(simState.Load()) == simAbsent {
		return
	}
	slot := modemSlot()
	if slot == 0 {
		return
	}
	liveSlot = slot
	f := cfg.Forward
	if cfg.Independent {
		f = *cfg.profile(slot)
	}
	if !f.Enabled {
		return
	}
	prefix := fmt.Sprintf("%d:", slot)
	if !seen[prefix+"ready"] {
		if e := baseline(slot); e != nil {
			forwardStatus = e.Error()
		}
		return
	}
	if c, e := current(); e != nil || c.id != "" {
		return
	}
	msgs, e := inbox()
	if e != nil {
		forwardStatus = e.Error()
		return
	}
	for _, m := range msgs {
		m.Slot = slot
		if seen[prefix+m.Hash] {
			continue
		}
		seen[prefix+m.Hash] = true
		if save("seen", seen) != nil {
			delete(seen, prefix+m.Hash)
			forwardStatus = "无法保存去重记录，已停止本轮转发"
			return
		}
		if matches(m, f) {
			status := deliverLocked(f, m)
			recordDelivery(f, m, status)
			if cfg.Forward == f || cfg.Independent && *cfg.profile(slot) == f {
				forwardStatus = status
			}
			return
		}
	}
}
func read(path string) string { b, _ := os.ReadFile(path); return strings.TrimSpace(string(b)) }
func sample(reset bool) bool {
	now := time.Now()
	if liveSlot == 0 || time.Now().Before(switchUntil) {
		return false
	}
	device := wwanDevice(endpoints())
	if device == "" {
		return false
	}
	base := "/sys/class/net/" + device + "/"
	boot := read("/proc/sys/kernel/random/boot_id")
	r, e := strconv.ParseUint(read(base+"statistics/rx_bytes"), 10, 64)
	t, e2 := strconv.ParseUint(read(base+"statistics/tx_bytes"), 10, 64)
	idx, e3 := strconv.ParseInt(read(base+"ifindex"), 10, 64)
	if e != nil || e2 != nil || e3 != nil {
		return false
	}
	meter.Cards[liveSlot-1].update(now, plan(liveSlot), device, boot, idx, r, t, meter.LastSlot != liveSlot || reset)
	meter.LastSlot = liveSlot
	return true
}
func (usage *Usage) collect(now time.Time, p, device, boot string, idx int64, r, t uint64, reset bool) {
	if reset || usage.Period != p {
		*usage = Usage{Since: now.Unix(), Period: p, LastRX: r, LastTX: t, Boot: boot, Ifindex: idx}
	}
	if usage.Device != "" && usage.Device != device {
		usage.LastRX, usage.LastTX = r, t
	} else if usage.Boot != boot || usage.Ifindex != idx {
		usage.LastRX, usage.LastTX = 0, 0
	}
	if usage.LastRX > r {
		usage.LastRX = 0
	}
	if usage.LastTX > t {
		usage.LastTX = 0
	}
	usage.Device = device
	usage.RX += r - usage.LastRX
	usage.TX += t - usage.LastTX
	usage.LastRX = r
	usage.LastTX = t
	usage.Boot = boot
	usage.Ifindex = idx
}
func handle(r Request) (reply, error) {
	if r.Op == "testCallNotify" || r.Op == "previewCallNotify" {
		return tryCallNotify(r)
	}
	if r.Op == "sip" {
		mu.Lock()
		s := cfg.SIP
		mu.Unlock()
		return sipStatus(s, r.Index), nil
	}
	mu.Lock()
	defer mu.Unlock()
	ok := reply{"ok": true}
	switch r.Op {
	case "callNotify":
		return reply{"config": cfg.CallNotify.withDefaults(), "defaultBody": callNotifyBody}, nil
	case "saveCallNotify":
		return ok, saveCallNotify(r.CallNotify)
	case "previewDial":
		return previewDial(r)
	case "previewRoute":
		return preview(r.SIP, r.Number)
	case "saveSip":
		return ok, configure(r.SIP)
	case "clearCalls":
		if r.Confirm != "clear" {
			return nil, bad
		}
		return ok, clearCalls()
	case "traffic", "saveTraffic", "reset":
		return trafficAction(r)
	case "forward", "saveForward", "testForward", "forwardTestStatus", "previewForward", "clearDeliveries":
		return forwardAction(r)
	case "at":
		return terminalAT(r)
	case "queries":
		return reply{"queries": queries, "activeSlot": liveSlot}, nil
	case "radio", "saveRadio", "applyRadio", "lockCell", "unlockCell":
		return radioAction(r)
	case "messages", "clearMessages", "removeMessage":
		return messageAction(r)
	case "changeIMEI":
		return changeIMEI(r)
	case "slot":
		return reply{"activeSlot": liveSlot}, nil
	}
	if unavailable() {
		return nil, busy
	}
	v, e := at("AT+CLCC")
	if e == nil && strings.Contains(v, "+CLCC:") {
		return nil, busy
	}
	if e != nil && (r.Op != "switch" || simPresence(simState.Load()) != simAbsent && probeSIM() != simAbsent) {
		return nil, busy
	}
	if (r.Op == "syncMessages" || r.Op == "send" || r.Op == "delete" || r.Op == "inbox") && (r.Slot < 1 || r.Slot > 2 || modemSlot() != r.Slot) {
		return nil, wrongSIM
	}
	switch r.Op {
	case "switch":
		if r.Slot != 0 {
			v, e := at("AT+GTCELLLOCK?")
			if e == nil && !unlocked(v) || e != nil && simPresence(simState.Load()) != simAbsent {
				return nil, errors.New("切换 SIM 前请先解除小区和频点锁定")
			}
		}
		radioCache = nil
		radioSlot = 0
		sample(false)
		liveSlot = 0
		meter.LastSlot = 0
		simState.Store(int32(simUnknown))
		absentStreak = 0
		switchUntil = time.Now().Add(10 * time.Second)
		syncSip()
		return ok, nil
	case "inbox":
		msgs, e := inbox()
		return reply{"msg": msgs}, e
	case "syncMessages":
		msgs, e := inbox()
		if e != nil {
			return nil, e
		}
		if modemSlot() != r.Slot {
			return nil, wrongSIM
		}
		return mergeInbox(r.Slot, msgs)
	case "send":
		if err := transmit(r.Number, r.Text); err != nil {
			return nil, err
		}
		return recordOutgoing(r.Slot, r.Number, r.Text), nil
	case "delete":
		msgs, e := inbox()
		if e != nil {
			return nil, e
		}
		for _, m := range msgs {
			if m.Index == r.Index && m.Hash == r.Hash && m.Index >= 0 {
				_, e = at(fmt.Sprintf("AT+CMGD=%d", m.Index))
				return ok, e
			}
		}
		return nil, errors.New("短信已变化，请刷新后再操作")
	}
	return nil, bad
}

var switchUntil time.Time

func unavailable() bool { return active.Load() || time.Now().Before(switchUntil) }
func serve(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(130 * time.Second))
	var r Request
	var result reply
	err := json.NewDecoder(io.LimitReader(c, 65536)).Decode(&r)
	if err == nil {
		result, err = handle(r)
	}
	if err != nil {
		result = reply{"error": err.Error()}
	}
	json.NewEncoder(c).Encode(result)
}
func main() {
	syscall.Umask(0077)
	dir = os.Args[1]
	if os.MkdirAll(dir, 0700) != nil || load("settings", &cfg) != nil || load("usage", &meter.Legacy) != nil || load("meter", &meter) != nil || load("seen", &seen) != nil {
		panic("配置不可用")
	}
	loadCallHistory()
	notify := cfg.CallNotify.withDefaults()
	callNotifySettings.Store(&notify)
	cfg.SIP.Gateway = migrateGateway(cfg.SIP.Gateway)
	cfg.SIP.migratePolicy()
	refreshSlot()
	restoreRadio()
	sample(false)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	const sock = "/var/run/phx-cellular.sock"
	os.Remove(sock)
	l, e := net.Listen("unix", sock)
	if e != nil {
		panic(e)
	}
	defer l.Close()
	syncSip()
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			go serve(c)
		}
	}()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	i := 0
	wasSwitching := false
	work := make(chan struct{}, 1)
	for {
		select {
		case <-ctx.Done():
			l.Close()
			mu.Lock()
			stopSip()
			flushCallHistory()
			sample(false)
			save("meter", meter)
			mu.Unlock()
			return
		case <-tick.C:
			flushCallHistory()
			i++
			mu.Lock()
			switching := time.Now().Before(switchUntil)
			if switching {
				wasSwitching = true
				mu.Unlock()
				continue
			}
			st := simPresence(simState.Load())
			needRefresh := wasSwitching || liveSlot == 0 ||
				(st == simAbsent && i%4 == 0) ||
				(st != simAbsent && i%6 == 0)
			if needRefresh {
				wasSwitching = false
				refreshSlot()
				st = simPresence(simState.Load())
			}
			syncSip()
			if st != simAbsent {
				if needRefresh {
					restoreRadio()
				}
				if i%2 == 0 {
					sample(false)
				}
				if i%12 == 0 {
					save("meter", meter)
				}
			}
			mu.Unlock()
			if st != simAbsent && i%6 == 0 {
				select {
				case work <- struct{}{}:
					go func() { defer func() { <-work }(); forward() }()
				default:
				}
			}
		}
	}
}

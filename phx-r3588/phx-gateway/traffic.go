package main

import (
	"errors"
	"maps"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

type simPresence int32

const (
	simUnknown simPresence = iota
	simAbsent
	simReady
)

var simState atomic.Int32
var absentStreak int
var wwanBounced bool

var probeSIM = defaultProbeSIM

func defaultProbeSIM() simPresence {
	v, e := terminalSend("AT+CPIN?")
	if v == "" {
		return simUnknown
	}
	if e == nil && strings.Contains(v, "+CPIN: READY") {
		return simReady
	}
	upper := strings.ToUpper(v)
	if strings.Contains(upper, "NOT READY") ||
		strings.Contains(upper, "SIM BUSY") ||
		strings.Contains(upper, "+CME ERROR: 14") {
		return simUnknown
	}
	if strings.Contains(upper, "NOT INSERTED") ||
		strings.Contains(upper, "SIM FAILURE") ||
		strings.Contains(upper, "+CME ERROR: 10") ||
		strings.Contains(upper, "+CME ERROR: 13") ||
		strings.Contains(upper, "+CME ERROR: 15") ||
		strings.Contains(upper, "+CPIN:") ||
		upper == "ERROR" || strings.HasSuffix(upper, "\nERROR") {
		return simAbsent
	}
	return simUnknown
}

var bounceWWAN = func() {
	auto, e := shell(2, "uci", "-q", "get", "network.wwan.auto")
	if e == nil && auto == "0" {
		return
	}
	if wwanDevice(endpoints()) == "" {
		return
	}
	shell(4, "ubus", "-t", "3", "call", "network.interface.wwan", "down")
	shell(4, "ubus", "-t", "3", "call", "network.interface.wwan", "up")
}

type Plan struct {
	Name, Mode   string
	Day          int
	Quota, Daily float64
}
type Count struct{ RX, TX uint64 }
type Bucket struct {
	Usage        Usage
	Days, Months map[string]Count
	Offset       int64
	Updated      int64
}
type Meter struct {
	Cards    [2]Bucket
	LastSlot int
	Legacy   Usage
}

var meter Meter

func boundary(t time.Time, day int) time.Time {
	last := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location())
	return time.Date(t.Year(), t.Month(), min(max(1, day), last.Day()), 0, 0, 0, 0, t.Location())
}
func cycle(now time.Time, day int) time.Time {
	t := boundary(now, day)
	if now.Before(t) {
		return boundary(t.AddDate(0, 0, -t.Day()), day)
	}
	return t
}
func period(now time.Time, day int) string { return cycle(now, day).Format("2006-01-02") }
func accumulate(rows map[string]Count, key string, limit int, rx, tx uint64) map[string]Count {
	if rows == nil {
		rows = map[string]Count{}
	}
	row := rows[key]
	row.RX += rx
	row.TX += tx
	rows[key] = row
	if len(rows) > limit {
		keys := []string{}
		for k := range rows {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		delete(rows, keys[0])
	}
	return rows
}
func (b *Bucket) update(now time.Time, p Plan, device, boot string, idx int64, rx, tx uint64, rebase bool) {
	u := &b.Usage
	current := period(now, p.Day)
	if b.Updated == 0 {
		rebase = true
	}
	if rebase && u.Since != 0 {
		u.LastRX = rx
		u.LastTX = tx
		u.Boot = boot
		u.Ifindex = idx
	}
	if current != u.Period {
		u.Period = current
		u.Since = now.Unix()
		u.RX = 0
		u.TX = 0
		b.Offset = 0
	}
	old := *u
	u.collect(now, current, device, boot, idx, rx, tx, rebase && b.Updated == 0)
	dr, dt := u.RX-old.RX, u.TX-old.TX
	b.Days = accumulate(b.Days, now.Format("2006-01-02"), 62, dr, dt)
	b.Months = accumulate(b.Months, now.Format("2006-01"), 24, dr, dt)
	b.Updated = now.Unix()
}
func plan(slot int) Plan {
	p := cfg.Plans[slot-1]
	if p.Day == 0 {
		p.Day = cfg.Day
		p.Quota = float64(cfg.Quota) * 1.073741824
	}
	if p.Mode == "" {
		p.Mode = "both"
	}
	return p
}
func amount(u Usage, mode string) int64 {
	if mode == "rx" {
		return int64(u.RX)
	}
	if mode == "tx" {
		return int64(u.TX)
	}
	return int64(u.RX + u.TX)
}
func trafficAction(r Request) (reply, error) {
	online := sample(false)
	slot := r.Slot
	if slot == 0 {
		slot = liveSlot
		if slot == 0 {
			slot = 1
		}
	}
	if slot < 1 || slot > 2 {
		return nil, bad
	}
	now := time.Now()
	b := &meter.Cards[slot-1]
	p := plan(slot)
	if r.Op == "saveTraffic" {
		next := r.Plan
		if next.Day == 0 {
			next = Plan{Day: r.Day, Quota: float64(r.Quota) * 1.073741824, Mode: "both"}
		}
		if next.Day < 1 || next.Day > 31 || next.Quota < 0 || next.Quota > 1e6 || next.Daily < 0 || next.Daily > 1e6 || len(next.Name) > 120 || next.Mode != "rx" && next.Mode != "tx" && next.Mode != "both" {
			return nil, errors.New("请检查套餐额度、计量方式和重置日")
		}
		if r.Calibration != nil && (*r.Calibration < 0 || *r.Calibration > 1e6) {
			return nil, errors.New("校准值无效")
		}
		c := cfg
		c.Plans[slot-1] = next
		if e := commit(c); e != nil {
			return nil, e
		}
		if p.Day != next.Day || b.Usage.Period != period(now, next.Day) {
			b.Usage.RX = 0
			b.Usage.TX = 0
			b.Usage.Period = period(now, next.Day)
			b.Offset = 0
			for k, d := range b.Days {
				if k >= b.Usage.Period {
					b.Usage.RX += d.RX
					b.Usage.TX += d.TX
				}
			}
		}
		if next.Mode != p.Mode {
			b.Offset = 0
		}
		p = next
		if r.Calibration != nil {
			b.Offset = int64(*r.Calibration*1e9) - amount(b.Usage, p.Mode)
		}
	}
	if r.Op == "reset" {
		*b = Bucket{}
		if slot == liveSlot {
			sample(false)
		}
	}
	if r.Op != "traffic" {
		if e := save("meter", meter); e != nil {
			return nil, e
		}
	}
	start := cycle(now, p.Day)
	next := boundary(start.AddDate(0, 0, 1-start.Day()).AddDate(0, 1, 0), p.Day)
	u := b.Usage
	u.Boot = ""
	u.LastTX = 0
	u.LastRX = 0
	total := max(int64(0), amount(u, p.Mode)+b.Offset)
	if u.Period != period(now, p.Day) {
		u.Period = period(now, p.Day)
		u.RX = 0
		u.TX = 0
		total = 0
	}
	return reply{"slot": slot, "activeSlot": liveSlot, "online": online && slot == liveSlot, "device": u.Device, "usage": u, "total": total, "days": maps.Clone(b.Days), "months": maps.Clone(b.Months), "today": now.Format("2006-01-02"), "next": next.Format("2006-01-02"), "updated": b.Updated, "plan": p, "day": p.Day, "quota": p.Quota, "legacy": meter.Legacy.RX + meter.Legacy.TX}, nil
}
func refreshSlot() {
	if unavailable() {
		return
	}
	n := modemSlot()
	if n != 0 {
		liveSlot = n
	} else {
		liveSlot = 0
	}
	prev := simPresence(simState.Load())
	st := probeSIM()
	if st != simUnknown {
		simState.Store(int32(st))
	}
	switch st {
	case simReady:
		absentStreak = 0
		wwanBounced = false
	case simAbsent:
		absentStreak++
		if prev == simReady {
			wwanBounced = false
		}
		// If a SIM was physically removed while wwan stayed up, bounce wwan once
		// so ncm.sh tears down the stale session and enters its SIM-insertion watcher.
		if absentStreak >= 2 && !wwanBounced {
			wwanBounced = true
			go bounceWWAN()
		}
	}
}

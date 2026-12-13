package main

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A plan belongs to a SIM position. A cell lock is deliberately temporary.
type RadioPlan struct {
	Mode      string
	NR, LTE   []int
	IMS, Auto bool
}
type CellTarget struct {
	RAT     string
	Channel int
	PCI     *int
}
type RadioCell struct {
	CellTarget
	Serving          bool
	Band             string
	RSRP, RSRQ, SINR *float64
}
type RadioState struct {
	Slot          int
	Modes         []string
	NR, LTE       []int
	Current       RadioPlan
	Cells         []RadioCell
	Locks         []CellTarget
	CellSupported bool
	sampled       time.Time
}

var radioCache *RadioState
var wrongSIM = errors.New("当前 SIM 已变化或未就绪，请重新读取")
var radioSlot int
var radioMessage string

func fieldLine(s, prefix string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(l, prefix))
		}
	}
	return ""
}

var optionGroup = regexp.MustCompile(`\(([^()]*)\)`)

func expandOptions(s string) []int {
	var out []int
	for _, part := range strings.Split(s, ",") {
		a, b, span := strings.Cut(strings.TrimSpace(part), "-")
		lo, e := strconv.Atoi(a)
		if e != nil || lo < 0 || lo > 10000 {
			continue
		}
		hi := lo
		if span {
			hi, e = strconv.Atoi(b)
			if e != nil || hi < lo || hi > lo+128 {
				continue
			}
		}
		for n := lo; n <= hi; n++ {
			out = append(out, n)
		}
	}
	return out
}

// FM650 GTACT codes use 501 for n1, but 5028 for n28.
func bandNo(n int) int {
	switch {
	case n > 5000:
		return n - 5000
	case n > 500:
		return n - 500
	case n > 100:
		return n - 100
	}
	return 0
}
func readBands(codes, active []int) ([]int, []int) {
	all, selected := []int{}, []int{}
	for _, code := range codes {
		if bandNo(code) == 0 {
			continue
		}
		all = append(all, bandNo(code))
		if slices.Contains(active, code) {
			selected = append(selected, bandNo(code))
		}
	}
	if len(selected) == len(all) {
		selected = []int{}
	}
	return all, selected
}
func decodeSignal(s string, max int, scale, base float64) *float64 {
	n, e := strconv.Atoi(s)
	if e != nil || n > max || n < 0 && (base != 0 || n < -100) {
		return nil
	}
	v := float64(n)*scale + base
	return &v
}
func parseCells(s string) []RadioCell {
	cells := []RadioCell{}
	for _, l := range strings.Split(s, "\n") {
		f := strings.Split(strings.ReplaceAll(l, " ", ""), ",")
		if len(f) < 12 || (f[0] != "1" && f[0] != "2") || (f[1] != "9" && f[1] != "4") {
			continue
		}
		serv := f[0] == "1"
		if serv && len(f) < 14 {
			continue
		}
		// GTCCINFO prints ARFCN and PCI in hex, the lock command takes decimal.
		ch, e := strconv.ParseUint(f[6], 16, 24)
		pci, err := strconv.ParseUint(f[7], 16, 16)
		if e != nil || err != nil {
			continue
		}
		n := int(pci)
		c := RadioCell{CellTarget: CellTarget{Channel: int(ch), PCI: &n}, Serving: serv}
		last := len(f) - 1
		if f[1] == "9" {
			c.RAT = "NR"
			if serv {
				c.Band = "n" + f[8]
			}
			c.RSRP = decodeSignal(f[last-1], 126, 1, -157)
			c.RSRQ = decodeSignal(f[last], 127, .5, -43.5)
			c.SINR = decodeSignal(f[last-3], 127, .5, -23.5)
		} else {
			c.RAT = "LTE"
			if serv {
				c.Band = "B" + f[8]
				c.SINR = decodeSignal(f[10], 100, .5, 0)
			}
			c.RSRP = decodeSignal(f[last-1], 97, 1, -141)
			c.RSRQ = decodeSignal(f[last], 34, .5, -20)
		}
		if validCell(c.CellTarget) {
			cells = append(cells, c)
		}
	}
	return cells
}
func validCell(c CellTarget) bool {
	max := 503
	if c.RAT == "NR" {
		max = 1007
	} else if c.RAT != "LTE" {
		return false
	}
	return c.Channel >= 0 && c.Channel <= 16777215 && (c.PCI == nil || *c.PCI >= 0 && *c.PCI <= max)
}
func unlocked(raw string) bool {
	return fieldLine(raw, "+GTCELLLOCK:") == "0" && strings.Count(raw, "+GTCELLLOCK:") == 1
}
func parseLocks(raw string) ([]CellTarget, bool) {
	locks := []CellTarget{}
	if unlocked(raw) {
		return locks, true
	}
	for _, l := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(l, "+GTCELLLOCK:") {
			continue
		}
		f := strings.Split(strings.ReplaceAll(strings.TrimPrefix(l, "+GTCELLLOCK:"), " ", ""), ",")
		if len(f) < 4 || (f[0] != "1" && f[0] != "2") {
			return nil, false
		}
		ch, e := strconv.Atoi(f[3])
		c := CellTarget{RAT: map[string]string{"0": "LTE", "1": "NR"}[f[1]], Channel: ch}
		if f[2] == "0" && len(f) >= 5 {
			pci, err := strconv.Atoi(f[4])
			if err != nil {
				return nil, false
			}
			c.PCI = &pci
		} else if f[2] != "1" {
			return nil, false
		}
		if e != nil || !validCell(c) {
			return nil, false
		}
		locks = append(locks, c)
	}
	return locks, len(locks) > 0
}
func readRadio(force bool) (*RadioState, error) {
	if !force && radioCache != nil && time.Since(radioCache.sampled) < 10*time.Second && radioCache.Slot == liveSlot {
		return radioCache, nil
	}
	if unavailable() {
		return nil, busy
	}
	s := &RadioState{Slot: modemSlot()}
	if s.Slot == 0 {
		return nil, wrongSIM
	}
	vals := map[string]string{}
	for _, q := range []string{"GTRAT=?", "GTRAT?", "GTACT=?", "GTACT?", "CAVIMS?"} {
		v, e := at("AT+" + q)
		if e != nil {
			return nil, e
		}
		vals[q] = fieldLine(v, "+"+strings.TrimRight(q, "=?")+":")
	}
	m := optionGroup.FindStringSubmatch(vals["GTRAT=?"])
	g := optionGroup.FindAllStringSubmatch(vals["GTACT=?"], -1)
	a := strings.Split(vals["GTACT?"], ",")
	if m == nil || len(g) < 9 || len(a) < 4 || (vals["CAVIMS?"] != "1" && vals["CAVIMS?"] != "0") {
		return nil, errors.New("模组未返回完整的网络能力")
	}
	for _, n := range expandOptions(m[1]) {
		k := strconv.Itoa(n)
		if modes[k] {
			s.Modes = append(s.Modes, k)
		}
	}
	s.Current.Mode = strings.TrimSpace(strings.Split(vals["GTRAT?"], ",")[0])
	s.Current.IMS = vals["CAVIMS?"] == "1"
	active := expandOptions(strings.Join(a[3:], ","))
	s.NR, s.Current.NR = readBands(expandOptions(g[8][1]), active)
	s.LTE, s.Current.LTE = readBands(expandOptions(g[5][1]), active)
	if !slices.Contains(s.Modes, s.Current.Mode) || len(s.NR) == 0 || len(s.LTE) == 0 {
		return nil, errors.New("模组频段或制式无法识别")
	}
	if raw, e := at("AT+GTCELLLOCK?"); e == nil {
		s.Locks, s.CellSupported = parseLocks(raw)
	}
	if raw, e := at("AT+GTCCINFO?"); e == nil {
		s.Cells = parseCells(raw)
	}
	if modemSlot() != s.Slot {
		return nil, wrongSIM
	}
	s.sampled = time.Now()
	radioCache = s
	return s, nil
}
func canonicalBands(bands, all []int) ([]int, error) {
	out := []int{}
	for _, n := range all {
		if slices.Contains(bands, n) {
			out = append(out, n)
		}
	}
	if len(out) != len(bands) {
		return nil, bad
	}
	if len(out) == len(all) {
		return []int{}, nil
	}
	return out, nil
}
func normalizePlan(plan RadioPlan, s *RadioState) (RadioPlan, error) {
	if !slices.Contains(s.Modes, plan.Mode) {
		return plan, bad
	}
	var e error
	plan.NR, e = canonicalBands(plan.NR, s.NR)
	if e != nil {
		return plan, e
	}
	plan.LTE, e = canonicalBands(plan.LTE, s.LTE)
	return plan, e
}
func bandCommand(v, all []int, nr bool) string {
	if len(v) == 0 {
		v = all
	}
	codes := []string{}
	for _, b := range v {
		code := 100 + b
		if nr {
			code = 500 + b
			if b >= 10 {
				code = 5000 + b
			}
		}
		codes = append(codes, strconv.Itoa(code))
	}
	return "AT+GTACT=,,," + strings.Join(codes, ",")
}
func cellCommand(c CellTarget) string {
	rat := 0
	if c.RAT == "NR" {
		rat = 1
	}
	if c.PCI == nil {
		return fmt.Sprintf("AT+GTCELLLOCK=1,%d,1,%d", rat, c.Channel)
	}
	return fmt.Sprintf("AT+GTCELLLOCK=1,%d,0,%d,%d", rat, c.Channel, *c.PCI)
}
func readyToWrite(slot int) error {
	if unavailable() || cfg.SIP.Enabled {
		return errors.New("请等待通话结束并停用 SIP 后再修改网络")
	}
	v, e := at("AT+CLCC")
	if e != nil || strings.Contains(v, "+CLCC:") {
		return busy
	}
	if slot < 1 || slot > 2 || modemSlot() != slot {
		return wrongSIM
	}
	return nil
}
func applyPlan(s *RadioState, p RadioPlan) (*RadioState, error) {
	if !s.CellSupported || len(s.Locks) != 0 {
		return nil, errors.New("请先解除小区和频点锁定")
	}
	before := s.Current
	cmds := []string{}
	if p.Mode != before.Mode {
		cmds = append(cmds, "AT+GTRAT="+p.Mode)
	}
	if !slices.Equal(p.NR, before.NR) {
		cmds = append(cmds, bandCommand(p.NR, s.NR, true))
	}
	if !slices.Equal(p.LTE, before.LTE) {
		cmds = append(cmds, bandCommand(p.LTE, s.LTE, false))
	}
	if p.IMS != before.IMS {
		v := "0"
		if p.IMS {
			v = "1"
		}
		cmds = append(cmds, "AT+CAVIMS="+v)
	}
	if len(cmds) == 0 {
		return s, nil
	}
	radioCache = nil
	for _, cmd := range cmds {
		if e := readyToWrite(s.Slot); e != nil {
			return nil, e
		}
		if _, e := at(cmd); e != nil {
			return nil, errors.New("模组未确认全部设置，部分更改可能已生效，请刷新锁定状态")
		}
	}
	out, e := readRadio(true)
	if e != nil {
		return nil, e
	}
	q := out.Current
	if s.Slot != out.Slot || p.Mode != q.Mode || p.IMS != q.IMS || !slices.Equal(p.NR, q.NR) || !slices.Equal(p.LTE, q.LTE) {
		return nil, errors.New("网络设置回读不一致，请刷新锁定状态")
	}
	return out, nil
}
func radioAction(r Request) (reply, error) {
	if r.Slot < 0 || r.Slot > 2 || r.Slot == 0 && r.Op != "radio" {
		return nil, bad
	}
	s, e := readRadio(r.Force || r.Op != "radio")
	if e != nil {
		return nil, e
	}
	slot := r.Slot
	if slot == 0 {
		slot = s.Slot
	}
	switch r.Op {
	case "saveRadio", "applyRadio":
		p, e := normalizePlan(r.Radio, s)
		if e != nil {
			return nil, e
		}
		if r.Op == "applyRadio" {
			if slot != s.Slot {
				return nil, wrongSIM
			}
			if e = readyToWrite(slot); e != nil {
				return nil, e
			}
			s, e = applyPlan(s, p)
			if e != nil {
				return nil, e
			}
		}
		next := cfg
		next.Radios[slot-1] = p
		if e = commit(next); e != nil {
			return nil, errors.New("配置文件保存失败，请刷新核对模组状态")
		}
		if slot == s.Slot {
			radioSlot = slot
			radioMessage = ""
		}
	case "lockCell", "unlockCell":
		if slot != s.Slot {
			return nil, wrongSIM
		}
		if !s.CellSupported {
			return nil, errors.New("无法确认当前锁定状态")
		}
		cmd := "AT+GTCELLLOCK=0"
		if r.Op == "lockCell" {
			if !validCell(r.Cell) {
				return nil, bad
			}
			cmd = cellCommand(r.Cell)
		}
		if e = readyToWrite(slot); e != nil {
			return nil, e
		}
		radioCache = nil
		if _, e = at(cmd); e != nil {
			return nil, e
		}
		s, e = readRadio(true)
		if e != nil {
			return nil, e
		}
		ok := s.CellSupported && s.Slot == slot
		if r.Op == "unlockCell" {
			ok = ok && len(s.Locks) == 0
		} else {
			ok = ok && len(s.Locks) == 1 && cellCommand(s.Locks[0]) == cmd
		}
		if !ok {
			return nil, errors.New("小区锁定回读不一致，请刷新核对")
		}
	case "radio":
	default:
		return nil, bad
	}
	return reply{"state": s, "plans": cfg.Radios, "message": radioMessage}, nil
}

// A slot becomes eligible once after service startup or a confirmed change.
// No periodic reads of band/cell state and no repeated writes on failure.
func restoreRadio() {
	if liveSlot < 1 || liveSlot > 2 || radioSlot == liveSlot || unavailable() {
		return
	}
	p := cfg.Radios[liveSlot-1]
	radioMessage = ""
	radioSlot = liveSlot
	if !p.Auto {
		return
	}
	if readyToWrite(liveSlot) != nil {
		radioMessage = "自动应用已跳过，请在线路空闲时手动应用"
		return
	}
	s, e := readRadio(true)
	if e == nil && s.Slot == liveSlot {
		p, e = normalizePlan(p, s)
		if e == nil {
			_, e = applyPlan(s, p)
		}
	} else {
		e = wrongSIM
	}
	if e != nil {
		radioMessage = "自动应用未完成，请核对当前设置"
	} else {
		radioMessage = "已核对当前 SIM 的自动应用设置"
	}
}

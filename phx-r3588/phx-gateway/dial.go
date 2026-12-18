package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Missing policy is the previous firmware's exact allow-list. Never broaden it on upgrade.
func (s *SIP) migratePolicy() {
	if s.Policy != "" {
		return
	}
	s.Policy = "off"
	if strings.TrimSpace(s.Allow) != "" {
		s.Policy = "allow"
	}
}
func numberList(raw string) (string, error) {
	items := strings.Fields(strings.NewReplacer(",", " ", "，", " ", ";", " ", "；", " ").Replace(raw))
	seen := map[string]bool{}
	out := []string{}
	for _, v := range items {
		if !phone.MatchString(v) && !(pattern.MatchString(v) && strings.HasSuffix(v, "*")) {
			return "", fmt.Errorf("号码规则 %q 无效，请填写完整号码或数字前缀加 *", v)
		}
		if !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	if len(out) > 256 {
		return "", errors.New("每个号码列表最多 256 条")
	}
	return strings.Join(out, "\n"), nil
}
func (s *SIP) validatePolicy() error {
	s.migratePolicy()
	var e error
	switch s.Policy {
	case "all", "off", "allow", "deny":
	default:
		return errors.New("未知的外呼策略")
	}
	if s.Allow, e = numberList(s.Allow); e != nil {
		return e
	}
	if s.Deny, e = numberList(s.Deny); e != nil {
		return e
	}
	if s.Policy == "allow" && s.Allow == "" {
		return errors.New("白名单为空，请添加号码或选择禁止全部外呼")
	}
	if s.Policy == "deny" && s.Deny == "" {
		return errors.New("黑名单为空，请添加号码或选择允许全部号码")
	}
	return nil
}
func listMatch(list, num string, deny bool) string {
	for _, p := range strings.Fields(list) {
		prefix := strings.HasSuffix(p, "*")
		v := strings.TrimSuffix(p, "*")
		match := func(n, x string) bool { return n == x || prefix && strings.HasPrefix(n, x) }
		if match(num, v) {
			return p
		}
		if deny { // Treat domestic and international forms alike for exclusions.
			domestic := func(x string) string {
				if strings.HasPrefix(x, "0086") {
					return x[4:]
				}
				return normalize(x)
			}
			if domestic(v) != "" && match(domestic(num), domestic(v)) {
				return p
			}
		}
	}
	return ""
}
func (s SIP) decide(from, num string) (string, string) {
	if s.Mode != "pbx" {
		var caller, callee Extension
		for _, u := range s.Users {
			if u.ID == from {
				caller = u
			}
			if u.ID == num {
				callee = u
			}
		}
		if !caller.Enabled {
			return "block", "主叫分机不存在或已停用"
		}
		if callee.ID != "" {
			if from == num {
				return "block", "不能呼叫本分机"
			}
			if !callee.Enabled {
				return "block", "目标分机已停用"
			}
			return "internal", "分机互拨，不使用 SIM 卡"
		}
		if !caller.Outbound {
			return "block", "该分机未开启蜂窝外呼权限"
		}
	}
	if !phone.MatchString(num) {
		return "block", "请输入 3 至 15 位电话号码，可带前导 +"
	}
	s.migratePolicy()
	switch s.Policy {
	case "all":
		return "mobile", "允许全部号码"
	case "allow":
		if p := listMatch(s.Allow, num, false); p != "" {
			return "mobile", "匹配白名单 " + p
		}
		return "block", "未匹配白名单"
	case "deny":
		if p := listMatch(s.Deny, num, true); p != "" {
			return "block", "匹配黑名单 " + p
		}
		return "mobile", "未匹配黑名单"
	default:
		return "block", "已禁止全部蜂窝外呼"
	}
}
func previewDial(r Request) (reply, error) {
	s := r.SIP
	s.Mode = "local"
	if err := s.validatePolicy(); err != nil {
		return nil, err
	}
	if r.Value == "" {
		return nil, errors.New("请先添加主叫分机")
	}
	if r.Number == "" {
		return nil, errors.New("请输入被叫号码")
	}
	seen := map[string]bool{}
	for _, x := range s.Users {
		if seen[x.ID] || !extID.MatchString(x.ID) {
			return nil, errors.New("请检查分机号码是否重复或无效")
		}
		seen[x.ID] = true
	}
	kind, reason := s.decide(r.Value, r.Number)
	return reply{"kind": kind, "reason": reason}, nil
}

type callRecord struct {
	notification                                ringEvent
	pending                                     chan struct{}
	filtered                                    bool
	ended                                       bool
	Time                                        int64
	Direction, Extension, Number, Result, Media string
	Seconds                                     int64
}

func newCall(dir, id, num string) *callRecord {
	now := time.Now()
	ev := ringEvent{id: rand.Text(), start: now, from: id, to: num, number: num, extension: id, target: num, direction: "outbound"}
	switch dir {
	case "来电":
		ev.direction, ev.from, ev.to, ev.target = "inbound", num, id, id
	case "内线":
		ev.direction = "internal"
	}
	return &callRecord{notification: ev, Time: now.Unix(), Direction: dir, Extension: id, Number: num, Result: "未接通"}
}
func (c *callRecord) blocked(reason string) {
	if strings.HasPrefix(reason, "匹配黑名单 ") {
		reason = "匹配黑名单"
	}
	c.filtered = true
	c.Result = "已拦截 · " + reason
}
func (c *callRecord) finish() {
	if !c.ended && c.Seconds > 0 {
		c.Seconds = time.Now().Unix() - c.Seconds
	}
	switch {
	case c.filtered:
		c.notify("blocked")
	case c.ended || c.Media != "":
		c.notify("ended")
	default:
		c.notify("missed")
	}
	row := *c
	row.notification = ringEvent{}
	row.pending = nil
	recordCall(row)
}
func (c *callRecord) connected() {
	c.Seconds = time.Now().Unix()
	c.Result = "已接通"
	c.Media = "音频未建立"
	c.notify("answered")
}
func (c *callRecord) mediaStatus(flow [2]bool) {
	switch {
	case flow[0] && flow[1]:
		c.Media = "网关已双向转发音频"
	case !flow[0] && !flow[1]:
		c.Media = "未检测到音频"
	case c.Direction == "内线" && !flow[0]:
		c.Media = "未收到主叫音频"
	case c.Direction == "内线":
		c.Media = "未收到被叫音频"
	case !flow[0]:
		c.Media = "未收到分机音频"
	default:
		c.Media = "未收到蜂窝音频"
	}
	c.Seconds = time.Now().Unix() - c.Seconds
	c.ended = true
}

package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The local conversation history is independent of SIM storage and forwarding.
// All operations are serialized by handle's gateway mutex.
const poolName = "sms-pool"
const poolLimit = 1000

type LocalMessage struct {
	ID        string `json:"id"`
	Slot      int    `json:"slot"`
	Peer      string `json:"peer"`
	Content   string `json:"content"`
	Timestamp string `json:"time"`
	Out       bool   `json:"out"`
}

func poolReply(rows []LocalMessage) reply { return reply{"rows": rows, "activeSlot": liveSlot} }
func readPool() ([]LocalMessage, error) {
	var rows []LocalMessage
	if load(poolName, &rows) != nil {
		return nil, errors.New("本地短信池读取失败")
	}
	return rows, nil
}
func writePool(rows []LocalMessage) (reply, error) {
	if len(rows) > poolLimit {
		rows = rows[len(rows)-poolLimit:]
	}
	if save(poolName, rows) != nil {
		return nil, errors.New("本地短信池保存失败")
	}
	return poolReply(rows), nil
}
func messageAction(r Request) (reply, error) {
	rows, e := readPool()
	if e != nil {
		return nil, e
	}
	switch r.Op {
	case "messages":
		return poolReply(rows), nil
	case "clearMessages":
		if r.Slot < 0 || r.Slot > 2 || r.Confirm != "clear" {
			return nil, bad
		}
		rows = slices.DeleteFunc(rows, func(m LocalMessage) bool { return r.Slot == 0 || r.Slot == m.Slot })
	case "removeMessage":
		if r.Hash == "" || r.Slot < 1 || r.Slot > 2 {
			return nil, bad
		}
		rows = slices.DeleteFunc(rows, func(m LocalMessage) bool { return m.ID == r.Hash && m.Slot == r.Slot })
	default:
		return nil, bad
	}
	return writePool(rows)
}
func mergeInbox(slot int, msgs []SMS) (reply, error) {
	rows, e := readPool()
	if e != nil {
		return nil, e
	}
	known := map[string]bool{}
	for _, m := range rows {
		known[m.ID] = true
	}
	added := 0
	for _, m := range msgs {
		key := fmt.Sprintf("%d:%s", slot, m.Hash)
		if known[key] || m.Sender == "" {
			continue
		}
		known[key] = true
		added++
		rows = append(rows, LocalMessage{key, slot, m.Sender, m.Content, m.Timestamp, false})
	}
	r := poolReply(rows)
	if added > 0 {
		r, e = writePool(rows)
		if e != nil {
			return nil, e
		}
	}
	r["added"] = added
	return r, nil
}
func recordOutgoing(slot int, peer, body string) reply {
	now := time.Now()
	id := fmt.Sprintf("tx:%x", sha256.Sum256([]byte(fmt.Sprint(now.UnixNano(), slot, peer, body))))
	rows, e := readPool()
	if e == nil {
		var result reply
		result, e = writePool(append(rows, LocalMessage{id, slot, peer, body, now.Format("2006-01-02 15:04:05"), true}))
		if e == nil {
			return result
		}
	}
	return reply{"sent": true, "warning": "已发送，但本地记录保存失败，请勿重复发送"}
}

var imeiPattern = regexp.MustCompile(`^[0-9]{15}$`)

func validIMEI(v string) bool {
	if !imeiPattern.MatchString(v) || v == strings.Repeat("0", 15) {
		return false
	}
	sum := 0
	for i, c := range v {
		n := int(c - '0')
		if i%2 == 1 {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
	}
	return sum%10 == 0
}
func readIMEI(cmd string) string {
	raw, e := at(cmd)
	if e != nil {
		return ""
	}
	for _, line := range strings.Split(raw, "\n") {
		v := strings.TrimSpace(line)
		if imeiPattern.MatchString(v) {
			return v
		}
	}
	return ""
}
func changeIMEI(r Request) (reply, error) {
	if !validIMEI(r.Value) || r.Value != r.Confirm || !imeiPattern.MatchString(r.Previous) || r.Value == r.Previous {
		return nil, errors.New("请检查两次输入的 IMEI、校验位及原串号")
	}
	if unavailable() || cfg.SIP.Enabled {
		return nil, errors.New("请先结束通话并停用 SIP")
	}
	if readIMEI("AT+SPIMEI?") != r.Previous || readIMEI("AT+CGSN") != r.Previous {
		return nil, errors.New("设备串号已变化或不支持此操作，请刷新核对")
	}
	calls, e := at("AT+CLCC")
	if e != nil || strings.Contains(calls, "+CLCC:") {
		return nil, busy
	}
	if _, e = at(`AT+SPIMEI=0,"` + r.Value + `"`); e != nil {
		return nil, errors.New("模组未确认修改，请刷新核对后再操作")
	}
	if readIMEI("AT+SPIMEI?") != r.Value || readIMEI("AT+CGSN") != r.Value {
		return nil, errors.New("写入后回读未一致，请核对模组状态，勿重复写入")
	}
	return reply{"ok": true}, nil
}

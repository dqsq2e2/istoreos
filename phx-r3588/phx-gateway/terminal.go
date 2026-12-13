package main

import (
	"errors"
	"strings"
	"unicode"
)

// Keep the modem's result codes, including ERROR and +CME ERROR. Other
// gateway operations still require an explicit OK from the modem.
var terminalSend = func(cmd string) (string, error) {
	return tool("-D", "at", cmd)
}

func terminalAT(r Request) (reply, error) {
	cmd := strings.Trim(r.Value, " ")
	if len(cmd) < 2 || len(cmd) > 1024 || !strings.EqualFold(cmd[:2], "AT") || strings.IndexFunc(cmd, unicode.IsControl) >= 0 || strings.ContainsAny(cmd, "\u2028\u2029") {
		return nil, bad
	}
	if r.Slot < 0 || r.Slot > 2 {
		return nil, wrongSIM
	}
	if unavailable() {
		return nil, busy
	}
	if r.Slot != 0 && r.Slot != modemSlot() {
		return nil, wrongSIM
	}
	v, e := terminalSend("AT" + cmd[2:])
	radioCache = nil
	if v == "" {
		if errors.Is(e, busy) {
			return nil, busy
		}
		return nil, errors.New("未收到模块响应，请检查端口和模块状态，重试前先核实命令是否生效")
	}
	return reply{"text": v, "ok": e == nil}, nil
}

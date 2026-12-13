package main

import (
	"errors"
	"strings"
	"testing"
)

func TestCustomAT(t *testing.T) {
	old, oldAT, oldCache := terminalSend, at, radioCache
	defer func() { terminalSend, at, radioCache = old, oldAT, oldCache }()
	at = func(cmd string) (string, error) { return "+GTDUALSIM: 0,1\nOK", nil }
	count := 0
	terminalSend = func(cmd string) (string, error) { count++; return cmd + "\nOK", nil }
	for _, v := range []string{`AT+CMEE=2`, `AT+CGDCONT=1,"IPV4V6","My APN"`, `ATI`, `at+TEST=?`, `AT&V`, `AT+TEST="a;b"`} {
		res, e := handle(Request{Op: "at", Value: v, Slot: 1})
		if e != nil || res["text"] != "AT"+v[2:]+"\nOK" {
			t.Fatal(v, res, e)
		}
	}
	for _, v := range []string{"", "test", "AT\nAT", "AT\r", "AT\x00", "AT" + strings.Repeat("x", 1023)} {
		if _, e := handle(Request{Op: "at", Value: v}); e == nil {
			t.Fatal("invalid line accepted")
		}
	}
	if _, e := handle(Request{Op: "at", Slot: 2, Value: "ATI"}); e != wrongSIM || count != 6 {
		t.Fatal("wrong SIM or unexpected dispatch", e, count)
	}
	terminalSend = func(cmd string) (string, error) { return "+CME ERROR: 4", errors.New("exit 1") }
	res, e := handle(Request{Op: "at", Value: "AT+TEST"})
	if e != nil || res["text"] != "+CME ERROR: 4" || res["ok"] != false {
		t.Fatal("lost modem response")
	}
}

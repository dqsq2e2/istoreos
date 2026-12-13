package main

import (
	"os"
	"strings"
	"testing"
)

func TestLocalMessagePool(t *testing.T) {
	old := dir
	defer func() { dir = old }()
	dir = t.TempDir()
	m := []SMS{{Hash: "same", Sender: "10086", Content: "test", Timestamp: "2026-12-13"}}
	for _, slot := range []int{1, 2, 1} {
		if _, e := mergeInbox(slot, m); e != nil {
			t.Fatal(e)
		}
	}
	rows, e := readPool()
	if e != nil || len(rows) != 2 {
		t.Fatal(e)
	}
	if f, e := os.Stat(dir + "/" + poolName); e != nil || f.Mode().Perm() != 0600 {
		t.Fatal(e)
	}
	recordOutgoing(2, "10086", "test")
	if _, e = handle(Request{Op: "removeMessage", Slot: 2, Hash: rows[0].ID}); e != nil {
		t.Fatal(e)
	}
	rows, _ = readPool()
	if len(rows) != 3 || !rows[2].Out {
		t.Fatal("cross-slot delete")
	}
	handle(Request{Op: "removeMessage", Slot: 1, Hash: rows[0].ID})
	rows, _ = readPool()
	if len(rows) != 2 {
		t.Fatal("remove")
	}
	handle(Request{Op: "clearMessages", Slot: 1, Confirm: "clear"})
	rows, _ = readPool()
	if len(rows) != 2 {
		t.Fatal("clear unrelated")
	}
	if _, e = handle(Request{Op: "clearMessages"}); e == nil {
		t.Fatal("missing confirmation")
	}
	handle(Request{Op: "clearMessages", Confirm: "clear"})
	rows, _ = readPool()
	if len(rows) != 0 {
		t.Fatal("clear")
	}
}
func TestIMEIValidation(t *testing.T) {
	old, oldCfg := at, cfg
	defer func() { at = old; cfg = oldCfg }()
	cfg = Config{}
	id := "490154203237518"
	next := "356938035643809"
	write := 0
	accept := false
	calls := "OK"
	at = func(cmd string) (string, error) {
		switch cmd {
		case "AT+CLCC":
			return calls, nil
		case "AT+SPIMEI?", "AT+CGSN":
			return cmd + "\n" + id + "\nOK", nil
		}
		if cmd != `AT+SPIMEI=0,"`+next+`"` {
			t.Fatal("unexpected command")
		}
		write++
		if accept {
			id = next
		}
		return "OK", nil
	}
	if !validIMEI(next) || !validIMEI(id) || validIMEI(strings.Repeat("0", 15)) {
		t.Fatal("checksum")
	}
	r := Request{Op: "changeIMEI", Value: next, Confirm: next, Previous: id}
	for _, bad := range []string{"", "123", next + ";", next[:14] + "0"} {
		q := r
		q.Value = bad
		q.Confirm = bad
		if _, e := handle(q); e == nil {
			t.Fatal("invalid")
		}
	}
	calls = "+CLCC: 1"
	if _, e := handle(r); e == nil || write != 0 {
		t.Fatal("in call")
	}
	calls = "OK"
	if _, e := handle(r); e == nil || write != 1 {
		t.Fatal("bad readback")
	}
	accept = true
	if _, e := handle(r); e != nil || write != 2 {
		t.Fatal("write")
	}
	if _, e := handle(r); e == nil || write != 2 {
		t.Fatal("stale data")
	}
}

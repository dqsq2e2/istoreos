package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFM650Encoding(t *testing.T) {
	all := expandOptions("501,505,508,5028,5041,5077-5079")
	bands, chosen := readBands(all, all)
	if len(chosen) != 0 || !slices.Equal(bands, []int{1, 5, 8, 28, 41, 77, 78, 79}) {
		t.Fatal(bands, chosen)
	}
	if bandCommand([]int{1, 28, 79}, nil, true) != "AT+GTACT=,,,501,5028,5079" || bandCommand(nil, []int{1, 41}, false) != "AT+GTACT=,,,101,141" {
		t.Fatal("band encoding")
	}
	cs := parseCells("1,9,460,00,0,0,B09A0,2FC,79,20,106,71,71,79\n2,9,460,00,0,0,B09A0,1,100,70,65,75\n2,4,460,00,0,0,18A,0,100,80,60,20")
	if len(cs) != 3 || cs[0].Channel != 0xb09a0 || *cs[0].PCI != 764 || *cs[0].RSRP != -86 || *cs[0].SINR != 29.5 || *cs[1].RSRQ != -6 || cs[2].SINR != nil || *cs[2].RSRP != -81 {
		t.Fatal(cs)
	}
	if lock := cellCommand(cs[2].CellTarget); lock != "AT+GTCELLLOCK=1,0,0,394,0" {
		t.Fatal(lock)
	}
	for _, s := range []string{"1,1,0,600000,1007", "1,0,1,300"} {
		l, ok := parseLocks("+GTCELLLOCK: " + s)
		if !ok || cellCommand(l[0]) != "AT+GTCELLLOCK="+s {
			t.Error(s)
		}
	}
	for _, s := range []string{"1,1,0,0,1008", "1,0,0,0,504", "1,0,1,-1", "1,1,1,16777216", "1,0,0,10", ""} {
		if _, ok := parseLocks("+GTCELLLOCK: " + s); ok {
			t.Error(s)
		}
	}
}
func TestFM650Control(t *testing.T) {
	oldAT, oldDir, oldCfg, oldSlot, oldCache, prev, msg := at, dir, cfg, liveSlot, radioCache, radioSlot, radioMessage
	defer func() {
		at, dir, cfg, liveSlot, radioCache, radioSlot, radioMessage = oldAT, oldDir, oldCfg, oldSlot, oldCache, prev, msg
	}()
	dir = t.TempDir()
	cfg = Config{}
	liveSlot = 1
	radioCache = nil
	calls, writes := 0, 0
	sim := "0"
	call := ""
	bands := "501,5079"
	lock := "0"
	mode := "10"
	voice := "1"
	fail := false
	at = func(cmd string) (string, error) {
		calls++
		switch cmd {
		case "AT+GTDUALSIM?":
			return "+GTDUALSIM: " + sim + ",\"SUB1\"\nOK", nil
		case "AT+CLCC":
			return call + "\nOK", nil
		case "AT+GTRAT=?":
			return "+GTRAT: (2-4,10,14,16,20),(2,3,6),(2,3,6)", nil
		case "AT+GTRAT?":
			return "+GTRAT: " + mode + ",6,3", nil
		case "AT+GTACT=?":
			return "+GTACT: (1,2,4,10,14,17,20),(2,3,6),(2,3,6),(),(1,5,8),(101,103,105,108,134,138-141),(),(),(501,5079)", nil
		case "AT+GTACT?":
			return "+GTACT: 10,6,3,1,5,8,101,103,105,108,134,138,139,140,141," + bands, nil
		case "AT+CAVIMS?":
			return "+CAVIMS: " + voice, nil
		case "AT+GTCELLLOCK?":
			return "+GTCELLLOCK: " + lock, nil
		case "AT+GTCCINFO?":
			return "OK", nil
		}
		writes++
		if fail {
			return "OK", nil
		}
		switch {
		case strings.HasPrefix(cmd, "AT+GTCELLLOCK="):
			lock = strings.TrimPrefix(cmd, "AT+GTCELLLOCK=")
		case strings.HasPrefix(cmd, "AT+GTACT=,,,"):
			bands = strings.TrimPrefix(cmd, "AT+GTACT=,,,")
		case strings.HasPrefix(cmd, "AT+GTRAT="):
			mode = strings.TrimPrefix(cmd, "AT+GTRAT=")
		case strings.HasPrefix(cmd, "AT+CAVIMS="):
			voice = strings.TrimPrefix(cmd, "AT+CAVIMS=")
		default:
			t.Fatal(cmd)
		}
		return "OK", nil
	}
	if _, e := handle(Request{Op: "radio"}); e != nil {
		t.Fatal(e)
	}
	n := calls
	handle(Request{Op: "radio"})
	if calls != n {
		t.Fatal("cache")
	}
	radioCache.sampled = time.Now().Add(-time.Minute)
	handle(Request{Op: "radio"})
	if calls == n {
		t.Fatal("expiry")
	}
	p := RadioPlan{Mode: "16", NR: []int{79}, Auto: true}
	req := Request{Op: "saveRadio", Slot: 2, Radio: p}
	if _, e := handle(req); e != nil || cfg.Radios[1].Mode != "16" || writes != 0 {
		t.Fatal(e)
	}
	req.Op = "applyRadio"
	if _, e := handle(req); e != wrongSIM {
		t.Fatal(e)
	}
	req.Slot = 1
	call = "+CLCC: 1"
	if _, e := handle(req); e != busy {
		t.Fatal(e)
	}
	call = ""
	req.Radio.NR = []int{88}
	if _, e := handle(req); e == nil || writes != 0 {
		t.Fatal(e)
	}
	req.Radio = p
	if _, e := handle(req); e != nil || writes != 3 {
		t.Fatal(e, writes)
	}
	fail = true
	req.Radio.Mode = "3"
	if _, e := handle(req); e == nil || cfg.Radios[0].Mode != "16" {
		t.Fatal("readback")
	}
	fail = false
	if _, e := handle(Request{Op: "lockCell", Slot: 1, Cell: CellTarget{RAT: "NR", Channel: 600000}}); e != nil {
		t.Fatal(e)
	}
	if _, e := handle(Request{Op: "switch", Slot: 2}); e == nil {
		t.Fatal("switch while locked")
	}
	if _, e := handle(Request{Op: "unlockCell", Slot: 1}); e != nil {
		t.Fatal(e)
	}
	mode = "10"
	sim = "1"
	liveSlot = 2
	restoreRadio()
	if mode != "16" {
		t.Fatal("restore")
	}
	n = calls
	restoreRadio()
	if calls != n {
		t.Fatal("replay")
	}
}

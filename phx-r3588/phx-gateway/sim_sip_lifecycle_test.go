package main

import (
	"testing"
	"time"
)

func TestSwitchAutoPausesAndResumesSIP(t *testing.T) {
	oldAT, oldTerm, oldProbe, oldBounce := at, terminalSend, probeSIM, bounceWWAN
	oldCfg, oldSlot, oldUntil, oldSim := cfg, liveSlot, switchUntil, simState.Load()
	oldActive := active.Load()
	defer func() {
		mu.Lock()
		stopSip()
		at, terminalSend, probeSIM, bounceWWAN = oldAT, oldTerm, oldProbe, oldBounce
		cfg, liveSlot, switchUntil = oldCfg, oldSlot, oldUntil
		simState.Store(oldSim)
		active.Store(oldActive)
		absentStreak = 0
		wwanBounced = false
		mu.Unlock()
	}()

	bounceWWAN = func() {}
	active.Store(false)
	switchUntil = time.Time{}
	liveSlot = 2
	simState.Store(int32(simReady))

	// Enable local SIP on loopback via runSip/syncSip is avoided by using a non-existent gateway
	// so startSip enters the idle wait loop without needing a real netifd interface.
	cfg = Config{
		SIP: SIP{
			Enabled: true,
			Mode:    "local",
			Gateway: "wwan_test_missing:6",
			Route:   "off",
			Users:   []Extension{{ID: "1001", Password: "password1234", Enabled: true}},
		},
	}

	at = func(cmd string) (string, error) {
		switch cmd {
		case "AT+CLCC":
			return "OK", nil
		case "AT+GTCELLLOCK?":
			return "+GTCELLLOCK: 0\nOK", nil
		case "AT+GTDUALSIM?":
			return "+GTDUALSIM: 0,\"SUB1\",\"N\"\nOK", nil
		}
		return "OK", nil
	}

	mu.Lock()
	syncSip()
	if cancelSip == nil {
		mu.Unlock()
		t.Fatal("expected SIP goroutine started when SIM ready")
	}
	mu.Unlock()

	// Issue 2: switching SIM while SIP is enabled & idle must SUCCEED and auto-pause SIP.
	res, err := handle(Request{Op: "switch", Slot: 1})
	if err != nil || res["ok"] != true {
		t.Fatalf("switch while SIP enabled failed: res=%v err=%v", res, err)
	}
	if !cfg.SIP.Enabled {
		t.Fatal("cfg.SIP.Enabled should stay true across SIM switch")
	}
	if got := registration.Load(); got != "切卡中，已暂停" {
		t.Fatalf("registration during switch = %v, want 切卡中，已暂停", got)
	}
	mu.Lock()
	stopped := cancelSip == nil
	mu.Unlock()
	if !stopped {
		t.Fatal("SIP runtime should be stopped during switch")
	}

	// Switching while a call is actually active must still be rejected.
	mu.Lock()
	switchUntil = time.Time{}
	active.Store(true)
	mu.Unlock()
	if _, err := handle(Request{Op: "switch", Slot: 2}); err == nil {
		t.Fatal("expected switch rejected while call active")
	}
	active.Store(false)

	// Issue 3: after switch ends on an empty slot (simAbsent), SIP must stay paused with zero retries.
	probeSIM = func() simPresence { return simAbsent }
	mu.Lock()
	refreshSlot()
	syncSip()
	if cancelSip != nil {
		mu.Unlock()
		t.Fatal("SIP must stay stopped when SIM is absent")
	}
	if got := registration.Load(); got != "无 SIM 卡，已暂停" {
		mu.Unlock()
		t.Fatalf("registration when SIM absent = %v, want 无 SIM 卡，已暂停", got)
	}
	mu.Unlock()

	// Switching away from an empty slot must succeed even if AT+GTCELLLOCK? returns an error.
	at = func(cmd string) (string, error) {
		switch cmd {
		case "AT+CLCC":
			return "OK", nil
		case "AT+GTCELLLOCK?":
			return "", busy
		}
		return "OK", nil
	}
	if _, err := handle(Request{Op: "switch", Slot: 2}); err != nil {
		t.Fatalf("switch from empty slot failed when GTCELLLOCK errored: %v", err)
	}

	// Once SIM becomes ready and switch window passes, syncSip must automatically resume SIP.
	probeSIM = func() simPresence { return simReady }
	at = func(cmd string) (string, error) {
		if cmd == "AT+GTDUALSIM?" {
			return "+GTDUALSIM: 1,\"SUB2\",\"N\"\nOK", nil
		}
		return "OK", nil
	}
	mu.Lock()
	switchUntil = time.Time{}
	refreshSlot()
	syncSip()
	resumed := cancelSip != nil
	stopSip()
	mu.Unlock()
	if !resumed {
		t.Fatal("SIP should automatically resume once SIM becomes ready")
	}
}

func TestProbeSIMClassification(t *testing.T) {
	oldTerm := terminalSend
	defer func() { terminalSend = oldTerm }()

	cases := []struct {
		resp string
		err  error
		want simPresence
	}{
		{"+CPIN: READY\nOK", nil, simReady},
		{"AT+CPIN?\nERROR", busy, simAbsent},
		{"+CME ERROR: 10", busy, simAbsent},
		{"+CME ERROR: SIM not inserted", busy, simAbsent},
		{"+CPIN: SIM PIN\nOK", nil, simAbsent},
		{"+CPIN: NOT READY\nOK", nil, simUnknown},
		{"+CME ERROR: 14", busy, simUnknown},
		{"", busy, simUnknown}, // port busy/timeout must NOT flip state to absent
	}
	for _, tc := range cases {
		terminalSend = func(cmd string) (string, error) { return tc.resp, tc.err }
		if got := defaultProbeSIM(); got != tc.want {
			t.Errorf("resp=%q err=%v -> %v, want %v", tc.resp, tc.err, got, tc.want)
		}
	}
}

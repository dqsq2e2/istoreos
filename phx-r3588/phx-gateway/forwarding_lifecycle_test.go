package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// Run against a synthetic SIM and an isolated command path. No modem or network is used.
func TestSIMForwardingLifecycle(t *testing.T) {
	oldDir, oldCfg, oldSlot, oldSeen, oldStatus, oldHistory, oldAT := dir, cfg, liveSlot, seen, forwardStatus, deliveries, at
	defer func() {
		dir, cfg, liveSlot, seen, forwardStatus, deliveries, at = oldDir, oldCfg, oldSlot, oldSeen, oldStatus, oldHistory, oldAT
	}()
	dir = t.TempDir()
	cfg = Config{}
	seen = map[string]bool{}
	deliveries = nil
	slot := 1
	at = func(cmd string) (string, error) {
		switch cmd {
		case "AT+GTDUALSIM?":
			return fmt.Sprintf("+GTDUALSIM: %d,1\nOK", slot-1), nil
		case "AT+CLCC":
			return "OK", nil
		}
		return "", bad
	}
	t.Setenv("PATH", dir)
	t.Setenv("LOG", dir+"/requests")
	mock := `#!/bin/sh
case "$3" in
 -j) printf '%s\n' "$INBOX" ;;
 send) printf '%s\n' "$4" >> "$LOG"; echo 'sent successfully' ;;
 *) exit 1 ;;
esac
`
	if e := os.WriteFile(dir+"/sms_tool", []byte(mock), 0700); e != nil {
		t.Fatal(e)
	}
	set := func(text string) {
		t.Setenv("INBOX", fmt.Sprintf(`{"msg":[{"index":1,"sender":"12345","content":"%s"}]}`, text))
	}
	saveProfile := func(i int, num string) {
		_, e := handle(Request{Op: "saveForward", Slot: i, Independent: i != 0, Forward: Forward{Enabled: true, Channel: "sms", Target: num, BlockWords: "skip"}})
		if e != nil {
			t.Fatal(e)
		}
	}
	set("old")
	saveProfile(1, "11111")
	saveProfile(2, "22222")
	forward()
	set("skip")
	forward()
	set("first")
	forward()
	forward()
	slot = 2
	set("old2")
	forward()
	set("second")
	forward()
	forward()
	saveProfile(0, "33333")
	slot = 1
	set("stale")
	forward()
	set("third")
	forward()
	forward()
	got, err := os.ReadFile(dir + "/requests")
	if err != nil || strings.TrimSpace(string(got)) != "11111\n22222\n33333" || len(deliveries) != 3 {
		t.Fatal(err, string(got), deliveries, forwardStatus)
	}
}

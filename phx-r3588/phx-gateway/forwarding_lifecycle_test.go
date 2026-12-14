package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestForwardHeaderEditing(t *testing.T) {
	oldDir, oldCfg, oldSeen := dir, cfg, seen
	t.Cleanup(func() { dir, cfg, seen = oldDir, oldCfg, oldSeen })
	dir = t.TempDir()
	const original = "X-Api-Key: test:value\nX-Source: board"
	cfg = Config{Forward: Forward{Channel: "webhook", URL: "https://example.invalid/key", Headers: original, Secret: "signing-fixture"}}
	cfg.Slots[0].Headers = "X-Api-Key: sim-only"
	seen = map[string]bool{}
	read := func(slot int, include bool) reply {
		t.Helper()
		out, err := handle(Request{Op: "forward", Slot: slot, IncludeHeaders: include})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if read(0, false)["headers"] != nil || read(0, true)["headers"] != original || read(1, true)["headers"] != cfg.Slots[0].Headers {
		t.Fatal("header readback or profile scoping")
	}
	out, err := json.Marshal(read(0, true))
	if err != nil || strings.Contains(string(out), cfg.Forward.URL) || strings.Contains(string(out), cfg.Forward.Secret) {
		t.Fatal("unrelated credential returned")
	}
	for _, want := range []string{"X-Api-Key: new:value\nX-Source: board", "X-Source: board", ""} {
		_, err := handle(Request{Op: "saveForward", Forward: Forward{Channel: "webhook", Headers: want, ClearHeaders: want == ""}})
		if err != nil || read(0, true)["headers"] != want {
			t.Fatal("header save/readback", err)
		}
		var disk Config
		if err := load("settings", &disk); err != nil || disk.Forward.Headers != want || disk.Slots[0].Headers != cfg.Slots[0].Headers {
			t.Fatal("stored header mismatch", err)
		}
	}
}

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

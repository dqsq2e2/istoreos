// SPDX-License-Identifier: GPL-2.0-only
// PHX writes partition devices only. Never open the parent eMMC for writing.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

const board = "phx,phx-r3588"
const bootSize = 64 << 20
const rootLimit = 512 << 20
const placeholder = "root=PARTUUID=00000000-0000-0000-0000-000000000000"

var guid = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

type part struct {
	name, label, id string
	start, size     int64
}
type layout struct {
	boot, root, overlay part
	uuid                string
}
type payload struct{ boot, root []byte }

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func require(ok bool, msg string) {
	if !ok {
		panic(msg)
	}
}
func read(path string) string {
	b, e := os.ReadFile(path)
	must(e)
	return strings.TrimSpace(string(b))
}
func number(path string) int64 { v, e := strconv.ParseInt(read(path), 10, 64); must(e); return v }
func output(cmd string, args ...string) string {
	b, e := exec.Command(cmd, args...).Output()
	must(e)
	return strings.TrimSpace(string(b))
}
func matches(pattern string) []string { m, e := filepath.Glob(pattern); must(e); return m }
func field(s, key string) string {
	for _, line := range strings.Split(s, "\n") {
		if v, ok := strings.CutPrefix(line, key+"="); ok {
			return v
		}
	}
	return ""
}
func selectParts(parts []part, diskSize int64) layout {
	var l layout
	for i, p := range parts {
		require(p.start > 0 && p.size > 0 && p.start <= diskSize-p.size, "invalid partition range")
		for _, q := range parts[:i] {
			require(p.start+p.size <= q.start || q.start+q.size <= p.start, "overlapping partitions")
		}
		dest := map[string]*part{"istoreos-boot": &l.boot, "istoreos-root": &l.root, "istoreos-overlay": &l.overlay}[p.label]
		if dest == nil {
			continue
		}
		require(dest.name == "" && p.start >= 65536, "duplicate partition or reserved boot area")
		*dest = p
	}
	require(l.boot.size >= bootSize/512 && l.root.size > 0 && l.overlay.size >= 4096, "missing or undersized PHX partitions")
	return l
}
func device(p part) string { return "/dev/" + p.name }
func verifyNode(f *os.File, p part) {
	st, e := f.Stat()
	must(e)
	d := st.Sys().(*syscall.Stat_t).Rdev
	id := fmt.Sprintf("%d:%d", (d>>8)&0xfff, (d&255)|((d>>12)&0xffffff00))
	require(st.Mode()&(os.ModeDevice|os.ModeCharDevice) == os.ModeDevice && id == p.id, "partition device changed")
}
func discover() layout {
	require(strings.Contains("\x00"+read("/proc/device-tree/compatible"), "\x00"+board+"\x00"), "wrong hardware")
	uuid := ""
	for _, arg := range strings.Fields(read("/proc/cmdline")) {
		if strings.HasPrefix(arg, "root=") {
			require(uuid == "", "ambiguous root")
			uuid = strings.ToLower(strings.TrimPrefix(arg, "root=PARTUUID="))
		}
	}
	require(guid.MatchString(uuid), "expected root PARTUUID")
	var found []layout
	for _, disk := range matches("/sys/block/mmcblk[0-9]*") {
		if !regexp.MustCompile(`^mmcblk[0-9]+$`).MatchString(filepath.Base(disk)) || read(disk+"/device/type") != "MMC" {
			continue
		}
		var ps []part
		hasRoot := false
		for _, path := range matches(disk + "/" + filepath.Base(disk) + "p[0-9]*") {
			p := part{filepath.Base(path), field(read(path+"/uevent"), "PARTNAME"), read(path + "/dev"), number(path + "/start"), number(path + "/size")}
			ps = append(ps, p)
			hasRoot = hasRoot || p.label == "istoreos-root"
		}
		if !hasRoot {
			continue
		}
		l := selectParts(ps, number(disk+"/size"))
		l.uuid = uuid
		for _, p := range []part{l.boot, l.root, l.overlay} {
			f, e := os.Open(device(p))
			must(e)
			verifyNode(f, p)
			f.Close()
		}
		if strings.ToLower(output("/usr/sbin/blkid", "-s", "PARTUUID", "-o", "value", device(l.root))) == uuid {
			found = append(found, l)
		}
	}
	require(len(found) == 1, "no unique PHX eMMC matching live root")
	return found[0]
}
func (l layout) checkMounts(writing, reset bool) {
	root, overlay := false, false
	for _, line := range strings.Split(read("/proc/self/mountinfo"), "\n") {
		a := strings.Fields(line)
		require(len(a) > 6, "bad mountinfo")
		if a[4] == "/rom" {
			root = a[2] == l.root.id
		}
		if a[4] == "/overlay" {
			overlay = a[2] == l.overlay.id
		}
		if writing {
			require(a[2] != l.boot.id && a[2] != l.root.id && (!reset || a[2] != l.overlay.id), "upgrade target still mounted")
		}
	}
	require(writing || root, "running root mismatch")
	require((writing && reset) || overlay, "overlay mismatch")
}
func decode(b []byte, l layout) payload {
	const h = 88
	require(len(b) > h+bootSize+96 && string(b[:16]) == "PHX-SYSTEM-v1\x00\x00\x00", "not a PHX system package")
	n := binary.LittleEndian.Uint64(b[16:24])
	require(n > 96 && n <= rootLimit && (n+511)/512 <= uint64(l.root.size), "root size invalid")
	end := h + bootSize + int(n)
	require(len(b) > end && len(b)-end <= 65536, "invalid package length")
	p := payload{b[h : h+bootSize], b[h+bootSize : end]}
	a, r := sha256.Sum256(p.boot), sha256.Sum256(p.root)
	require(bytes.Equal(a[:], b[24:56]) && bytes.Equal(r[:], b[56:88]), "payload checksum mismatch")
	used := binary.LittleEndian.Uint64(p.root[40:48])
	require(string(p.root[:4]) == "hsqs" && used > 96 && used <= n && n-used < 65536, "invalid squashfs")
	require(string(p.boot[82:87]) == "FAT32" && string(p.boot[71:81]) == "ISTOREBOOT" && bytes.Count(p.boot, []byte(placeholder)) == 1 && guid.MatchString(l.uuid), "bad boot image or UUID")
	pos := bytes.Index(p.boot, []byte(placeholder)) + len("root=PARTUUID=")
	copy(p.boot[pos:], l.uuid)
	return p
}
func load(path string, l layout) payload {
	st, e := os.Stat(path)
	must(e)
	require(st.Mode().IsRegular() && st.Size() <= bootSize+rootLimit+65536+88, "invalid file")
	var meta struct {
		Devices []string `json:"supported_devices"`
		Version struct{ Target string }
	}
	must(json.Unmarshal([]byte(output("/usr/bin/fwtool", "-q", "-i", "-", path)), &meta))
	require(len(meta.Devices) == 1 && meta.Devices[0] == board && meta.Version.Target == "rockchip/armv8", "incorrect firmware metadata")
	b, e := os.ReadFile(path)
	must(e)
	return decode(b, l)
}
func writeVerified(f *os.File, data []byte) {
	_, e := f.WriteAt(data, 0)
	must(e)
	must(f.Sync())
	h := sha256.New()
	_, e = io.CopyN(h, io.NewSectionReader(f, 0, int64(len(data))), int64(len(data)))
	must(e)
	sum := sha256.Sum256(data)
	require(bytes.Equal(h.Sum(nil), sum[:]), "readback mismatch")
}
func apply(l layout, p payload, reset bool, open func(part) *os.File) {
	root := open(l.root)
	defer root.Close()
	boot := open(l.boot)
	defer boot.Close()
	var overlay *os.File
	if reset {
		overlay = open(l.overlay)
		defer overlay.Close()
	}
	writeVerified(root, p.root)
	writeVerified(boot, p.boot)
	if reset {
		marker := make([]byte, 512)
		copy(marker, "RESET000\n")
		writeVerified(overlay, marker)
	}
}
func main() {
	defer func() {
		if err := recover(); err != nil {
			fmt.Fprintln(os.Stderr, "PHX upgrade:", err)
			os.Exit(1)
		}
	}()
	l := discover()
	if len(os.Args) == 2 && os.Args[1] == "boot" {
		fmt.Println(device(l.boot))
		return
	}
	require(len(os.Args) == 3, "expected check, keep or reset and firmware path")
	mode := os.Args[1]
	writing, reset := mode == "keep" || mode == "reset", mode == "reset"
	require(writing || mode == "check", "unknown operation")
	l.checkMounts(writing, reset)
	p := load(os.Args[2], l)
	fmt.Fprintf(os.Stderr, "PHX system: boot=%s root=%s overlay=%s\n", l.boot.name, l.root.name, l.overlay.name)
	if writing {
		apply(l, p, reset, func(target part) *os.File {
			f, e := os.OpenFile(device(target), os.O_RDWR|syscall.O_NOFOLLOW, 0)
			must(e)
			verifyNode(f, target)
			return f
		})
	}
}

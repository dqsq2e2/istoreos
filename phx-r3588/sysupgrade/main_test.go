package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"testing"
)

func fake(first int, recovery bool) []part {
	var parts []part
	start := int64(65536)
	if recovery {
		parts = append(parts, part{"mmcblk0p1", "PHX_RECOVERY", "", start, 458718})
		start = 524288
	}
	for i, label := range []string{"istoreos-boot", "istoreos-root", "istoreos-overlay", "data"} {
		size := int64(1048576)
		if i == 0 {
			size = 131072
		}
		parts = append(parts, part{fmt.Sprint("mmcblk0p", first+i), label, "", start, size})
		start += size
	}
	return parts
}
func rejects(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Error("accepted unsafe target or image")
		}
	}()
	f()
}
func TestBadLayouts(t *testing.T) {
	for _, change := range []func([]part){func(ps []part) { ps[0].size++; ps[0].size += 64 }, func(ps []part) { ps[1].start = 32768 }, func(ps []part) { ps[1].size = 1024 }, func(ps []part) { ps[4].label = "istoreos-root" }, func(ps []part) { ps[3].label = "unknown" }} {
		ps := fake(2, true)
		change(ps)
		rejects(t, func() { selectParts(ps, 1<<28) })
	}
}
func TestSystemImage(t *testing.T) {
	path := os.Getenv("PHX_IMAGE")
	if path == "" {
		t.Skip("set PHX_IMAGE to exercise real firmware")
	}
	for _, c := range []struct {
		name  string
		first int
		rk    bool
	}{{"RKdev", 2, true}, {"plain", 1, false}, {"plain-gap", 2, false}} {
		for _, reset := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-reset-%v", c.name, reset), func(t *testing.T) {
				ps := fake(c.first, c.rk)
				l := selectParts(ps, 1<<28)
				l.uuid = "0aaabbbb-cccc-dddd-eeee-ffff00001234"
				b, e := os.ReadFile(path)
				must(e)
				p := decode(b, l)
				require(bytes.Contains(p.boot, []byte("root=PARTUUID="+l.uuid)), "wrong UUID")
				dir := t.TempDir()
				reserved := []string{"GPT", "loader", "environment", "data"}
				if c.rk {
					reserved = append(reserved, "PHX_RECOVERY")
				}
				if !reset {
					reserved = append(reserved, "istoreos-overlay")
				}
				for _, n := range reserved {
					must(os.WriteFile(dir+"/"+n, []byte("protected"), 0600))
				}
				apply(l, p, reset, func(q part) *os.File {
					for _, n := range reserved {
						require(n != q.label, "protected write")
					}
					f, err := os.Create(dir + "/" + q.label)
					must(err)
					return f
				})
				for _, n := range reserved {
					require(read(dir+"/"+n) == "protected", "changed protected area")
				}
				for _, q := range []part{l.root, l.boot} {
					f, e := os.Open(dir + "/" + q.label)
					must(e)
					defer f.Close()
					h := sha256.New()
					_, e = io.Copy(h, f)
					must(e)
					d := p.root
					if q == l.boot {
						d = p.boot
					}
					want := sha256.Sum256(d)
					require(bytes.Equal(want[:], h.Sum(nil)), "unexpected bytes")
				}
				if reset {
					marker, e := os.ReadFile(dir + "/" + l.overlay.label)
					must(e)
					require(len(marker) == 512 && string(marker[:9]) == "RESET000\n", "bad reset marker")
				}
				copy(p.boot[bytes.Index(p.boot, []byte("root=PARTUUID="+l.uuid)):], placeholder)
				p.root[97] ^= 1
				rejects(t, func() { decode(b, l) })
				rejects(t, func() { decode(b[:512], l) })
			})
		}
	}
}

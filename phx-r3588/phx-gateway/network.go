package main

import (
	"encoding/json"
	"net/netip"
	"regexp"
	"strings"
)

// Resolve the netifd logical interface on every refresh. Never persist leased addresses.
type netAddress struct {
	Address   string
	Mask      int
	Preferred *int
}
type networkState struct {
	Name     string `json:"interface"`
	Device   string `json:"l3_device"`
	Up       bool
	V4       []netAddress `json:"ipv4-address"`
	V6       []netAddress `json:"ipv6-address"`
	Assigned []struct {
		Local netAddress `json:"local-address"`
	} `json:"ipv6-prefix-assignment"`
}

var deviceName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`)

func networks(raw string) []Endpoint {
	var dump struct {
		Interfaces []networkState `json:"interface"`
	}
	out := []Endpoint{}
	if json.Unmarshal([]byte(raw), &dump) != nil {
		return out
	}
	for _, i := range dump.Interfaces {
		if !i.Up || i.Name == "" || i.Device == "lo" || !deviceName.MatchString(i.Device) {
			continue
		}
		for _, a := range i.Assigned {
			i.V6 = append(i.V6, a.Local)
		}
		for _, addresses := range [][]netAddress{i.V4, i.V6} {
			var chosen Endpoint
			for _, a := range addresses {
				ip, err := netip.ParseAddr(a.Address)
				if err != nil || !ip.IsGlobalUnicast() || a.Preferred != nil && *a.Preferred == 0 {
					continue
				}
				prefix, err := ip.Prefix(a.Mask)
				if err != nil {
					continue
				}
				family := "4"
				if ip.Is6() {
					family = "6"
				}
				chosen = Endpoint{Key: i.Name + ":" + family, Network: i.Name, Device: i.Device, IP: ip.String(), Subnet: prefix.String()}
				if ip.IsPrivate() {
					break
				}
			}
			if chosen.IP != "" {
				out = append(out, chosen)
			}
		}
	}
	return out
}
func endpoints() []Endpoint {
	raw, e := shell(3, "ubus", "call", "network.interface", "dump")
	if e != nil {
		return []Endpoint{}
	}
	return networks(raw)
}

// Dual-stack children normally share the modem netdev. Read its counters once.
func wwanDevice(eps []Endpoint) string {
	for _, name := range []string{"wwan", "wwan_4", "wwan_6"} {
		for _, e := range eps {
			if e.Network == name && deviceName.MatchString(e.Device) && e.Device != "." && e.Device != ".." {
				return e.Device
			}
		}
	}
	return ""
}
func migrateGateway(old string) string {
	if key, ok := map[string]string{"lan4": "lan:4", "lan6": "lan:6", "wan4": "wan:4", "wan6": "wan6:6", "wwan4": "wwan_4:4", "wwan6": "wwan_6:6"}[old]; ok {
		return key
	}
	return old
}
func wanZone(key string) bool {
	name, _, _ := strings.Cut(key, ":")
	zone, e := shell(3, "fw4", "-q", "network", name)
	return e == nil && zone == "wan"
}

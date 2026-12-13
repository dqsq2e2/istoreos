package main

import "testing"

func TestDynamicInterfaces(t *testing.T) {
	raw := `{"interface":[{"interface":"custom","up":true,"l3_device":"br-office","ipv4-address":[{"address":"10.8.1.3","mask":24}],"ipv6-prefix-assignment":[{"local-address":{"address":"fd00::1","mask":64}}]},{"interface":"data_6","up":true,"l3_device":"rmnet0","ipv6-address":[{"address":"fe80::1","mask":64},{"address":"2001:db8:1::3","mask":64}]},{"interface":"gone","up":false,"l3_device":"eth2","ipv4-address":[{"address":"10.2.3.4","mask":24}]},{"interface":"parent","up":true,"l3_device":"rmnet0"}]}`
	v := networks(raw)
	if len(v) != 3 || v[0].Key != "custom:4" || v[0].Subnet != "10.8.1.0/24" || v[1].Key != "custom:6" || v[2].Key != "data_6:6" || v[2].Device != "rmnet0" || v[2].Subnet != "2001:db8:1::/64" {
		t.Fatal(v)
	}
}

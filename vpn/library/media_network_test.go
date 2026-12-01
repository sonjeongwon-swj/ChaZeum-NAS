package library

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"testing"
)

func TestMediaRequiresNewApprovalForChangedNetwork(t *testing.T) {
	devices, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, dev := range devices {
		addrs, _ := dev.Addrs()
		for _, addr := range addrs {
			p, e := netip.ParsePrefix(addr.String())
			if e != nil {
				continue
			}
			ip := p.Addr().String()
			if _, _, e := InterfaceFor(ip); e != nil {
				continue
			}
			for _, feature := range []Feature{{Address: ip, MediaInterface: "old-interface-fixture"}, {Address: ip, MediaPrefix: "192.0.2.0/24"}} {
				err := RunMedia(context.Background(), feature, func() { t.Fatal("unexpected media listener") })
				if err == nil || !strings.Contains(err.Error(), "다시 선택") {
					t.Fatalf("stale media network: %v", err)
				}
			}
			return
		}
	}
	t.Skip("no private LAN available on this runner")
}

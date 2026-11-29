package main

import (
	"bytes"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"
	"golang.zx2c4.com/wireguard/tun/tuntest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// Both endpoints use real OS UDP sockets. Static loopback tests have no need
// to subscribe to system routing notifications.
type loopbackBind struct{ conn.Bind }

func testEngine(t tun.Device, k string) (*device.Device, error) {
	return engineWithBind(t, k, 0, loopbackBind{conn.NewDefaultBind()})
}
func keyForTest(t *testing.T) string {
	t.Helper()
	k, e := privateKey()
	if e != nil {
		t.Fatal(e)
	}
	return k
}
func portForTest(t *testing.T, d *device.Device) string {
	t.Helper()
	s, e := d.IpcGet()
	if e != nil {
		t.Fatal(e)
	}
	for _, line := range strings.Split(s, "\n") {
		if v, ok := strings.CutPrefix(line, "listen_port="); ok && v != "0" {
			return v
		}
	}
	t.Fatal("missing listen port")
	return ""
}
func TestRegistrationAndRouting(t *testing.T) {
	s, c := keyForTest(t), keyForTest(t)
	server := Config{Secret: s, PC: "NASBOX"}
	g, e := approve(&server, "CZ6R."+pub(c), []string{"192.168.12.3"}, "nas.example.org", 51820)
	if e != nil {
		t.Fatal(e)
	}
	tests := []struct {
		name string
		test func() bool
	}{
		{"registration round trip", func() bool {
			v, e := parseGrant(grantCode(g), pub(c))
			return e == nil && v.Server == pub(s) && v.ID == 2
		}},
		{"approval bound to client", func() bool { _, e := parseGrant(grantCode(g), pub(keyForTest(t))); return e != nil }},
		{"reject low order public key", func() bool {
			_, e := approve(&server, "CZ6R."+strings.Repeat("0", 64), g.LAN, g.WAN, g.Port)
			return e != nil
		}},
		{"reject self enrollment", func() bool { _, e := approve(&server, "CZ6R."+pub(s), g.LAN, g.WAN, g.Port); return e != nil }},
		{"repeat approval retains address", func() bool {
			a, e := approve(&server, "CZ6R."+pub(c), g.LAN, g.WAN, g.Port)
			return e == nil && a.ID == g.ID && len(server.Peers) == 1
		}},
		{"second peer unique address", func() bool {
			a, e := approve(&server, "CZ6R."+pub(keyForTest(t)), g.LAN, g.WAN, g.Port)
			return e == nil && a.ID == 3
		}},
		{"registered LAN first", func() bool {
			v := candidates(g, []netip.Prefix{netip.MustParsePrefix("192.168.12.91/24")})
			return len(v) == 2 && v[0].Local && !v[1].Local
		}},
		{"outside goes to configured VPN", func() bool {
			v := candidates(g, []netip.Prefix{netip.MustParsePrefix("192.168.11.91/24")})
			return len(v) == 1 && !v[0].Local && v[0].Address == "nas.example.org:51820"
		}},
		{"duplicate private IP does not select self", func() bool {
			v := candidates(g, []netip.Prefix{netip.MustParsePrefix("192.168.12.3/24")})
			return len(v) == 1 && !v[0].Local
		}},
		{"no WAN registered fails closed", func() bool { v := g; v.WAN = ""; return len(candidates(v, nil)) == 0 }},
		{"no public LAN advertisement", func() bool { v := g; v.LAN = []string{"9.9.9.9"}; return v.validate(pub(c)) != nil }},
		{"invalid external address refused", func() bool { v := g; v.WAN = "x'; example"; return v.validate(pub(c)) != nil }},
		{"local binding is loopback", func() bool { return strings.Contains(binding(pub(s), true, "NASBOX"), "|127.0.0.1|") }},
		{"remote binding scoped to host", func() bool {
			return strings.Contains(peerEntry(pub(s), overlay(pub(s), 1).String(), "", false), "allowed_ip="+overlay(pub(s), 1).String()+"/32\n")
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if !test.test() {
				t.Fatal(test.name)
			}
		})
	}
}
func TestLiveEncryptedUDP(t *testing.T) {
	s, c := keyForTest(t), keyForTest(t)
	ks, kc := pub(s), pub(c)
	st, ct := tuntest.NewChannelTUN(), tuntest.NewChannelTUN()
	sd, e := testEngine(st.TUN(), s)
	if e != nil {
		t.Fatal(e)
	}
	defer sd.Close()
	cd, e := testEngine(ct.TUN(), c)
	if e != nil {
		t.Fatal(e)
	}
	defer cd.Close()
	serverIP, clientIP := overlay(ks, 1), overlay(ks, 2)
	allowed := peerEntry(kc, clientIP.String(), "", false)
	ep := "127.0.0.1:" + portForTest(t, sd)
	if e = cd.IpcSet(peerEntry(ks, serverIP.String(), ep, false)); e != nil {
		t.Fatal(e)
	}
	req := tuntest.Ping(serverIP, clientIP)
	reply := tuntest.Ping(clientIP, serverIP)
	inject := func(t *testing.T, ch chan []byte, b []byte) {
		t.Helper()
		select {
		case ch <- b:
		case <-time.After(3 * time.Second):
			t.Fatal("input timeout")
		}
	}
	expect := func(t *testing.T, ch chan []byte, b []byte, wait time.Duration, allowed bool) {
		t.Helper()
		select {
		case got := <-ch:
			if !allowed || !bytes.Equal(got, b) {
				t.Fatal("unexpected plaintext delivery")
			}
		case <-time.After(wait):
			if allowed {
				t.Fatal("authenticated delivery timed out")
			}
		}
	}
	t.Run("unregistered peer cannot reach server", func(t *testing.T) {
		inject(t, ct.Outbound, req)
		expect(t, st.Inbound, req, 200*time.Millisecond, false)
	})
	if e = sd.IpcSet(allowed); e != nil {
		t.Fatal(e)
	}
	if e = cd.IpcSet("public_key=" + ks + "\nremove=true\n" + peerEntry(ks, serverIP.String(), ep, false)); e != nil {
		t.Fatal(e)
	}
	t.Run("registered peer encrypts and delivers packet", func(t *testing.T) { inject(t, ct.Outbound, req); expect(t, st.Inbound, req, 5*time.Second, true) })
	t.Run("reply returns through same authenticated peers", func(t *testing.T) {
		inject(t, st.Outbound, reply)
		expect(t, ct.Inbound, reply, 5*time.Second, true)
		if !hasHandshake(cd, ks) || !hasHandshake(sd, kc) {
			t.Fatal("missing handshake")
		}
	})
	t.Run("revocation immediately stops delivery", func(t *testing.T) {
		if e := sd.IpcSet("public_key=" + kc + "\nremove=true\n"); e != nil {
			t.Fatal(e)
		}
		inject(t, ct.Outbound, req)
		expect(t, st.Inbound, req, 250*time.Millisecond, false)
	})
}

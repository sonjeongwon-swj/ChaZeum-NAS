//go:build smblive

package main

import (
	"bytes"
	"context"

	"golang.zx2c4.com/wireguard/tun/netstack"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"
)

// A disk-backed test SMB server runs on loopback. The only path from the SMB
// client to the server-side forwarder is the independently keyed WireGuard pair.
func TestSMBThroughVPN(t *testing.T) {
	addr := os.Getenv("CZ_TEST_SMB")
	password := os.Getenv("CZ_TEST_PASSWORD")
	if addr == "" || password == "" {
		t.Fatal("Start the private loopback test server through tests/live_smb.py")
	}
	h, _, e := net.SplitHostPort(addr)
	if e != nil || h != "127.0.0.1" {
		t.Fatal("only a local test server is supported")
	}
	sk, ck := keyForTest(t), keyForTest(t)
	ks, kc := pub(sk), pub(ck)
	si, ci := overlay(ks, 1), overlay(ks, 2)
	st, sn, e := netstack.CreateNetTUN([]netip.Addr{si}, nil, 1380)
	if e != nil {
		t.Fatal(e)
	}
	ct, cn, e := netstack.CreateNetTUN([]netip.Addr{ci}, nil, 1380)
	if e != nil {
		t.Fatal(e)
	}
	sd, e := testEngine(st, sk)
	if e != nil {
		t.Fatal(e)
	}
	defer sd.Close()
	cd, e := testEngine(ct, ck)
	if e != nil {
		t.Fatal(e)
	}
	defer cd.Close()
	if e = sd.IpcSet(peerEntry(kc, ci.String(), "", false)); e != nil {
		t.Fatal(e)
	}
	if e = cd.IpcSet(peerEntry(ks, si.String(), "127.0.0.1:"+portForTest(t, sd), false)); e != nil {
		t.Fatal(e)
	}
	listener, e := sn.ListenTCPAddrPort(netip.AddrPortFrom(si, 445))
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	go func() {
		for {
			v, e := listener.Accept()
			if e != nil {
				return
			}
			go func(v net.Conn) {
				defer v.Close()
				up, e := net.DialTimeout("tcp4", addr, 3*time.Second)
				if e != nil {
					return
				}
				defer up.Close()
				go func() { io.Copy(up, v); up.(*net.TCPConn).CloseWrite() }()
				io.Copy(v, up)
			}(v)
		}
	}()
	// The SMB fixture uses a loopback TCP entrance into the client virtual stack.
	proxy, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer proxy.Close()
	go func() {
		for {
			v, e := proxy.Accept()
			if e != nil {
				return
			}
			go func(v net.Conn) {
				defer v.Close()
				ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
				defer cancel()
				up, e := cn.DialContextTCPAddrPort(ctx, netip.AddrPortFrom(si, 445))
				if e != nil {
					return
				}
				defer up.Close()
				go func() { io.Copy(up, v); up.CloseWrite() }()
				io.Copy(v, up)
			}(v)
		}
	}()
	port := strconv.Itoa(proxy.Addr().(*net.TCPAddr).Port)
	client := func(t *testing.T, op string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "python", "../tests/smb_client.py", op, port)
		result, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatalf("SMB %s failed: %s", op, result)
		}
		return bytes.TrimSpace(result)
	}
	var digest []byte
	t.Run("create and close via SMB", func(t *testing.T) {
		digest = client(t, "write")
		if len(digest) != 64 {
			t.Fatal("missing file digest")
		}
	})
	t.Run("new SMB session reopens identical bytes", func(t *testing.T) {
		b := client(t, "read")
		if !bytes.Equal(b, digest) {
			t.Fatal("file content changed")
		}
		t.Logf("262144 bytes, SHA-256 %s", digest)
	})
	t.Run("read only share refuses creation", func(t *testing.T) { client(t, "readonly") })
	t.Run("wrong SMB password denied", func(t *testing.T) { client(t, "badpass") })
	if !hasHandshake(cd, ks) || !hasHandshake(sd, kc) {
		t.Fatal("file transfer requires both WG handshakes")
	}
}

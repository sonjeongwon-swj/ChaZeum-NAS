package main

import (
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"
)

func engine(t tun.Device, secret string, port int) (*device.Device, error) {
	return engineWithBind(t, secret, port, conn.NewDefaultBind())
}
func engineWithBind(t tun.Device, secret string, port int, b conn.Bind) (*device.Device, error) {
	d := device.NewDevice(t, b, device.NewLogger(device.LogLevelSilent, ""))
	if e := d.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=%d\n", secret, port)); e != nil {
		d.Close()
		return nil, e
	}
	if e := d.Up(); e != nil {
		d.Close()
		return nil, e
	}
	return d, nil
}
func peerEntry(key, ip, endpoint string, keep bool) string {
	s := "public_key=" + key + "\nreplace_allowed_ips=true\nallowed_ip=" + ip + "/32\n"
	if endpoint != "" {
		s += "endpoint=" + endpoint + "\n"
	}
	if keep {
		s += "persistent_keepalive_interval=25\n"
	}
	return s
}
func boundPeer(d *device.Device, key, endpoint string) bool {
	// UAPI includes private material. Only the selected peer's endpoint and
	// handshake are inspected; never publish the raw response.
	v, e := d.IpcGet()
	if e != nil {
		return false
	}
	selected, seen := false, false
	observed := ""
	for _, line := range strings.Split(v, "\n") {
		k, s, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if k == "public_key" {
			if selected {
				break
			}
			selected = s == key
			continue
		}
		if !selected {
			continue
		}
		switch k {
		case "endpoint":
			observed = s
		case "last_handshake_time_sec":
			seen = s != "" && s != "0"
		}
	}
	return selected && seen && (endpoint == "" || observed == endpoint)
}
func hasHandshake(d *device.Device, key string) bool { return boundPeer(d, key, "") }
func echoListener(ip net.IP) (*net.UDPConn, error) {
	return net.ListenUDP("udp4", &net.UDPAddr{IP: ip, Port: echoPort})
}
func echoLoop(c *net.UDPConn) {
	var b [33]byte
	for {
		n, a, e := c.ReadFromUDP(b[:])
		if e != nil {
			return
		}
		if n == 32 {
			_, _ = c.WriteToUDP(b[:n], a)
		}
	}
}
func probe(src, dst net.IP, timeout time.Duration) bool {
	c, e := net.DialUDP("udp4", &net.UDPAddr{IP: src}, &net.UDPAddr{IP: dst, Port: echoPort})
	if e != nil {
		return false
	}
	defer c.Close()
	var q, a [32]byte
	if _, e = rand.Read(q[:]); e != nil {
		return false
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, e = c.Write(q[:]); e != nil {
			return false
		}
		until := time.Now().Add(400 * time.Millisecond)
		if until.After(deadline) {
			until = deadline
		}
		c.SetReadDeadline(until)
		if n, e := c.Read(a[:]); e == nil && n == 32 && subtle.ConstantTimeCompare(q[:], a[:]) == 1 {
			return true
		}
	}
	return false
}

var errNoRoute = errors.New("등록한 NAS와 암호화 연결을 확인하지 못했습니다.")

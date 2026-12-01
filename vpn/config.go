package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const defaultPort = 51820
const echoPort = 53261

type Peer struct {
	Key string
	ID  byte
}
type Grant struct {
	Server string
	Client string
	ID     byte
	PC     string
	LAN    []string
	WAN    string
	Port   int
}
type Config struct {
	Secret       string
	PC           string
	LAN          []string
	WAN          string
	Port         int
	Peers        []Peer
	Registration *Grant
}

func initialConfig(isServer bool, accountDomain func() (string, error)) (Config, error) {
	c := Config{Port: defaultPort}
	if isServer {
		// Clients use the server name from their grant, never their own name.
		name, err := accountDomain()
		if err != nil {
			return Config{}, fmt.Errorf("Windows의 로컬 계정용 컴퓨터 이름을 읽을 수 없습니다: %w", err)
		}
		if !validPC(name) {
			return Config{}, errors.New("Windows의 로컬 계정용 컴퓨터 이름을 NAS 연결 정보에 사용할 수 없습니다.")
		}
		c.PC = name
	}
	secret, err := privateKey()
	if err != nil {
		return Config{}, err
	}
	c.Secret = secret
	return c, nil
}

func privateKey() (string, error) {
	k, e := ecdh.X25519().GenerateKey(rand.Reader)
	if e != nil {
		return "", e
	}
	return hex.EncodeToString(k.Bytes()), nil
}
func pub(secret string) string {
	b, e := hex.DecodeString(secret)
	if e != nil {
		return ""
	}
	k, e := ecdh.X25519().NewPrivateKey(b)
	if e != nil {
		return ""
	}
	return hex.EncodeToString(k.PublicKey().Bytes())
}
func validKey(k string) bool {
	b, e := hex.DecodeString(k)
	if e != nil || len(b) != 32 || hex.EncodeToString(b) != k {
		return false
	}
	// Reject low-order X25519 public keys before registering a peer.
	scalar := make([]byte, 32)
	scalar[0] = 8
	sk, _ := ecdh.X25519().NewPrivateKey(scalar)
	pk, e := ecdh.X25519().NewPublicKey(b)
	if e != nil {
		return false
	}
	_, e = sk.ECDH(pk)
	return e == nil
}
func overlay(key string, id byte) netip.Addr {
	h := sha256.Sum256([]byte(key))
	return netip.AddrFrom4([4]byte{10, byte(16 + int(h[0])%224), h[1], id})
}
func validPC(s string) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) < 1 || utf8.RuneCountInString(s) > 15 || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c >= 0xac00 && c <= 0xd7a3) {
			return false
		}
	}
	return true
}
func hostValid(s string) bool {
	if s == "" {
		return true
	}
	if ip, e := netip.ParseAddr(s); e == nil {
		return ip.Is4() && ip.IsGlobalUnicast() && !ip.IsLoopback()
	}
	if len(s) > 253 || !strings.Contains(s, ".") {
		return false
	}
	letter := false
	for _, l := range strings.Split(s, ".") {
		if len(l) == 0 || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for _, c := range l {
			if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
				letter = true
				continue
			}
			if c != '-' && (c < '0' || c > '9') {
				return false
			}
		}
	}
	return letter
}
func (g Grant) validate(client string) error {
	if !validKey(g.Server) || !validKey(g.Client) || g.Server == g.Client || g.Client != client || !validPC(g.PC) || g.ID < 2 || g.ID > 254 || g.Port < 1 || g.Port > 65535 || !hostValid(g.WAN) || len(g.LAN) > 12 || len(g.LAN) == 0 && g.WAN == "" {
		return errors.New("서버 승인 코드의 기기·주소 정보가 일치하지 않습니다.")
	}
	for _, s := range g.LAN {
		a, e := netip.ParseAddr(s)
		if e != nil || !a.Is4() || !a.IsPrivate() || a == overlay(g.Server, 1) {
			return errors.New("승인 코드의 내부 주소를 확인하세요.")
		}
	}
	return nil
}
func grantCode(g Grant) string {
	b, _ := json.Marshal(g)
	return "CZ6G." + base64.RawURLEncoding.EncodeToString(b)
}
func parseGrant(s, client string) (Grant, error) {
	var g Grant
	s = strings.TrimSpace(s)
	if len(s) > 4096 || !strings.HasPrefix(s, "CZ6G.") {
		return g, errors.New("서버가 발급한 CZ6G 승인 코드를 붙여넣으세요.")
	}
	b, e := base64.RawURLEncoding.DecodeString(s[5:])
	if e != nil {
		return g, e
	}
	if e = json.Unmarshal(b, &g); e != nil {
		return g, e
	}
	return g, g.validate(client)
}
func approve(c *Config, request string, lan []string, wan string, port int) (Grant, error) {
	key, ok := strings.CutPrefix(strings.TrimSpace(request), "CZ6R.")
	if !ok || !validKey(key) {
		return Grant{}, errors.New("사용자 앱의 CZ6R 기기 요청을 붙여넣으세요.")
	}
	id := byte(0)
	used := [256]bool{}
	for _, p := range c.Peers {
		used[p.ID] = true
		if p.Key == key {
			id = p.ID
		}
	}
	if id == 0 {
		for i := 2; i <= 254; i++ {
			if !used[i] {
				id = byte(i)
				break
			}
		}
	}
	if id == 0 {
		return Grant{}, errors.New("등록 가능한 기기 수를 초과했습니다.")
	}
	g := Grant{Server: pub(c.Secret), Client: key, ID: id, PC: c.PC, LAN: lan, WAN: wan, Port: port}
	if e := g.validate(key); e != nil {
		return Grant{}, e
	}
	if !slices.ContainsFunc(c.Peers, func(p Peer) bool { return p.Key == key }) {
		c.Peers = append(c.Peers, Peer{key, id})
	}
	c.LAN = lan
	c.WAN = wan
	c.Port = port
	return g, nil
}
func lanCandidates() ([]string, []netip.Prefix) {
	var list []string
	var subnets []netip.Prefix
	devs, _ := net.Interfaces()
	for _, d := range devs {
		if d.Flags&net.FlagUp == 0 || d.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 || strings.HasPrefix(strings.ToUpper(d.Name), "CZNAS6") {
			continue
		}
		addrs, _ := d.Addrs()
		for _, v := range addrs {
			p, e := netip.ParsePrefix(v.String())
			if e == nil && p.Addr().Is4() && p.Addr().IsPrivate() {
				subnets = append(subnets, p)
				if !slices.Contains(list, p.Addr().String()) && len(list) < 12 {
					list = append(list, p.Addr().String())
				}
			}
		}
	}
	return list, subnets
}

type Candidate struct {
	Address string
	Local   bool
}

func candidates(g Grant, subnets []netip.Prefix) []Candidate {
	var out []Candidate
	port := strconv.Itoa(g.Port)
	for _, s := range g.LAN {
		ip, _ := netip.ParseAddr(s)
		if slices.ContainsFunc(subnets, func(p netip.Prefix) bool { return p.Contains(ip) && p.Addr() != ip }) {
			out = append(out, Candidate{net.JoinHostPort(s, port), true})
		}
	}
	if g.WAN != "" {
		out = append(out, Candidate{net.JoinHostPort(g.WAN, port), false})
	}
	return out
}
func binding(key string, local bool, pc string) string {
	if local {
		return fmt.Sprintf("CZ6|@L6:%s|127.0.0.1|%s", key, pc)
	}
	return fmt.Sprintf("CZ6|@C6:%s|%s|%s", key, overlay(key, 1), pc)
}

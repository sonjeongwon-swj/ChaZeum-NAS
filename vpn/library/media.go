package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const directoryService = "urn:schemas-upnp-org:service:ContentDirectory:1"
const connectionService = "urn:schemas-upnp-org:service:ConnectionManager:1"
const deviceType = "urn:schemas-upnp-org:device:MediaServer:1"

var formats = map[string]string{".mp4": "video/mp4", ".m4v": "video/mp4", ".mkv": "video/x-matroska", ".mov": "video/quicktime", ".avi": "video/x-msvideo", ".ts": "video/mp2t", ".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".flac": "audio/flac", ".wav": "audio/wav", ".ogg": "audio/ogg", ".aac": "audio/aac", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png"}

func escaped(s string) string { var b bytes.Buffer; xml.EscapeText(&b, []byte(s)); return b.String() }
func objectID(name string) string {
	if name == "." {
		return "0"
	}
	return base64.RawURLEncoding.EncodeToString([]byte(name))
}
func resolveID(id string) (string, bool) {
	if id == "0" {
		return ".", true
	}
	b, e := base64.RawURLEncoding.DecodeString(id)
	s := string(b)
	for _, part := range strings.Split(s, "/") {
		if internalName(part) || strings.HasPrefix(part, ".") {
			return "", false
		}
	}
	return s, e == nil && localName(s)
}

type Media struct {
	Root      *os.Root
	Base, UDN string
	Network   netip.Prefix
}

func NewMedia(root, base string, network netip.Prefix) (*Media, error) {
	dir, err := openDir(root)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte("ChaZeumNAS/DLNA/" + base))
	s := hex.EncodeToString(sum[:16])
	return &Media{dir, strings.TrimSuffix(base, "/"), "uuid:" + s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:], network}, nil
}
func (m *Media) node(name string, info fs.FileInfo) string {
	parent := objectID(path.Dir(name))
	title := info.Name()
	if name == "." {
		parent = "-1"
		title = "차즘 미디어"
	}
	attrs := ` id="` + objectID(name) + `" parentID="` + parent + `" restricted="1"`
	if info.IsDir() {
		return "<container" + attrs + "><dc:title>" + escaped(title) + "</dc:title><upnp:class>object.container.storageFolder</upnp:class></container>"
	}
	media := formats[strings.ToLower(path.Ext(name))]
	if media == "" {
		return ""
	}
	class := "object.item.videoItem"
	if strings.HasPrefix(media, "audio/") {
		class = "object.item.audioItem.musicTrack"
	} else if strings.HasPrefix(media, "image/") {
		class = "object.item.imageItem.photo"
	}
	return "<item" + attrs + "><dc:title>" + escaped(title) + "</dc:title><upnp:class>" + class + `</upnp:class><res protocolInfo="http-get:*:` + media + `:*" size="` + strconv.FormatInt(info.Size(), 10) + `">` + escaped(m.Base+"/media/"+objectID(name)) + "</res></item>"
}
func (m *Media) describe() string {
	service := func(kind, id, key string) string {
		return "<service><serviceType>" + kind + "</serviceType><serviceId>urn:upnp-org:serviceId:" + id + "</serviceId><SCPDURL>/spec/" + key + "</SCPDURL><controlURL>/control/" + key + "</controlURL><eventSubURL>/events/" + key + "</eventSubURL></service>"
	}
	return `<?xml version="1.0" encoding="utf-8"?><root xmlns="urn:schemas-upnp-org:device-1-0"><specVersion><major>1</major><minor>0</minor></specVersion><device><deviceType>` + deviceType + "</deviceType><friendlyName>차즘 NAS 미디어</friendlyName><manufacturer>ChaZeum NAS</manufacturer><modelName>ChaZeum NAS</modelName><UDN>" + m.UDN + "</UDN><serviceList>" + service(directoryService, "ContentDirectory", "directory") + service(connectionService, "ConnectionManager", "connection") + "</serviceList></device></root>"
}

type browseRequest struct {
	Body struct {
		Browse struct {
			ObjectID       string
			BrowseFlag     string
			StartingIndex  int
			RequestedCount int
		} `xml:"Browse"`
	} `xml:"Body"`
}

func (m *Media) soap(r *http.Request) (string, bool) {
	service := directoryService
	if r.URL.Path == "/control/connection" {
		service = connectionService
	}
	svc, action, ok := strings.Cut(strings.Trim(r.Header.Get("SOAPACTION"), "\" "), "#")
	if !ok || svc != service {
		return "", false
	}
	var inner string
	switch service + "#" + action {
	case directoryService + "#Browse":
		var req browseRequest
		if xml.NewDecoder(io.LimitReader(r.Body, 65536)).Decode(&req) != nil {
			return "", false
		}
		q := req.Body.Browse
		name, ok := resolveID(q.ObjectID)
		if !ok || q.StartingIndex < 0 || q.RequestedCount < 0 {
			return "", false
		}
		info, err := m.Root.Lstat(filepath.FromSlash(name))
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return "", false
		}
		var items []string
		if q.BrowseFlag == "BrowseMetadata" {
			if s := m.node(name, info); s != "" {
				items = append(items, s)
			}
		} else if q.BrowseFlag == "BrowseDirectChildren" && info.IsDir() {
			entries, err := fs.ReadDir(m.Root.FS(), name)
			if err != nil {
				return "", false
			}
			for _, entry := range entries {
				if entry.Type()&os.ModeSymlink != 0 || (strings.HasPrefix(entry.Name(), ".") || internalName(entry.Name())) {
					continue
				}
				rel := path.Join(name, entry.Name())
				if !localName(rel) {
					continue
				}
				detail, e := entry.Info()
				if e == nil {
					if s := m.node(rel, detail); s != "" {
						items = append(items, s)
					}
				}
			}
		} else {
			return "", false
		}
		total := len(items)
		start := min(q.StartingIndex, total)
		end := total
		if q.RequestedCount > 0 {
			end = start + min(q.RequestedCount, total-start)
		}
		didl := `<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/">` + strings.Join(items[start:end], "") + "</DIDL-Lite>"
		inner = fmt.Sprintf("<Result>%s</Result><NumberReturned>%d</NumberReturned><TotalMatches>%d</TotalMatches><UpdateID>1</UpdateID>", escaped(didl), end-start, total)
	case directoryService + "#GetSearchCapabilities":
		inner = "<SearchCaps></SearchCaps>"
	case directoryService + "#GetSortCapabilities":
		inner = "<SortCaps></SortCaps>"
	case directoryService + "#GetSystemUpdateID":
		inner = "<Id>1</Id>"
	case connectionService + "#GetProtocolInfo":
		inner = "<Source>http-get:*:video/mp4:*,http-get:*:audio/mpeg:*,http-get:*:image/jpeg:*</Source><Sink></Sink>"
	case connectionService + "#GetCurrentConnectionIDs":
		inner = "<ConnectionIDs>0</ConnectionIDs>"
	case connectionService + "#GetCurrentConnectionInfo":
		inner = "<RcsID>-1</RcsID><AVTransportID>-1</AVTransportID><ProtocolInfo></ProtocolInfo><PeerConnectionManager></PeerConnectionManager><PeerConnectionID>-1</PeerConnectionID><Direction>Output</Direction><Status>OK</Status>"
	default:
		return "", false
	}
	return `<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:` + action + `Response xmlns:u="` + service + `">` + inner + "</u:" + action + "Response></s:Body></s:Envelope>", true
}
func (m *Media) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip, e := netip.ParseAddr(host)
	if err != nil || e != nil || !m.Network.Contains(ip.Unmap()) {
		http.Error(w, "Local network only", 403)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.HasPrefix(r.URL.Path, "/media/") && (r.Method == "GET" || r.Method == "HEAD") {
		name, ok := resolveID(strings.TrimPrefix(r.URL.Path, "/media/"))
		kind := formats[strings.ToLower(path.Ext(name))]
		if !ok || kind == "" {
			http.NotFound(w, r)
			return
		}
		f, err := m.Root.Open(filepath.FromSlash(name))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("transferMode.dlna.org", "Streaming")
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
		return
	}
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	switch {
	case r.URL.Path == "/description.xml" && r.Method == "GET":
		io.WriteString(w, m.describe())
	case (r.URL.Path == "/spec/directory" || r.URL.Path == "/spec/connection") && r.Method == "GET":
		io.WriteString(w, serviceDescription(strings.TrimPrefix(r.URL.Path, "/spec/")))
	case (r.URL.Path == "/control/directory" || r.URL.Path == "/control/connection") && r.Method == "POST":
		s, ok := m.soap(r)
		if !ok {
			http.Error(w, "Invalid UPnP request", 400)
			return
		}
		io.WriteString(w, s)
	default:
		http.NotFound(w, r)
	}
}

// Only send discovery responses to the LAN interface selected by the administrator.
func (m *Media) discovery(ctx context.Context, c *net.UDPConn, lan *net.Interface) {
	group := &net.UDPAddr{IP: net.ParseIP("239.255.255.250"), Port: 1900}
	types := []string{"upnp:rootdevice", m.UDN, deviceType, directoryService, connectionService}
	usn := func(st string) string {
		if st == m.UDN {
			return st
		}
		return m.UDN + "::" + st
	}
	u, _ := url.Parse(m.Base)
	ip := net.ParseIP(u.Hostname())
	sender, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
	if err != nil {
		return
	}
	defer sender.Close()
	notify := func(mode string) {
		for _, st := range types {
			line := "NOTIFY * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nNT: " + st + "\r\nNTS: ssdp:" + mode + "\r\nUSN: " + usn(st) + "\r\nCACHE-CONTROL: max-age=1800\r\nLOCATION: " + m.Base + "/description.xml\r\nSERVER: Windows/10 UPnP/1.0 ChaZeumNAS/6.3\r\n\r\n"
			_, _ = sender.WriteToUDP([]byte(line), group)
		}
	}
	notify("alive")
	defer notify("byebye")
	announced := time.Now()
	var data [4096]byte
	recent := map[netip.Addr]time.Time{}
	for ctx.Err() == nil {
		if time.Since(announced) > 10*time.Minute {
			notify("alive")
			announced = time.Now()
			clear(recent)
		}
		c.SetReadDeadline(time.Now().Add(time.Second))
		n, from, e := c.ReadFromUDP(data[:])
		if e != nil {
			if ne, ok := e.(net.Error); ok && ne.Timeout() {
				continue
			}
			return
		}
		addr, ok := netip.AddrFromSlice(from.IP)
		addr = addr.Unmap()
		if !ok || !m.Network.Contains(addr) || from.Port < 1024 && from.Port != 1900 {
			continue
		}
		lines := strings.Split(string(data[:n]), "\r\n")
		if len(lines) < 3 || lines[0] != "M-SEARCH * HTTP/1.1" {
			continue
		}
		headers := map[string]string{}
		for _, line := range lines[1:] {
			k, v, ok := strings.Cut(line, ":")
			if ok {
				headers[strings.ToLower(k)] = strings.TrimSpace(v)
			}
		}
		if !strings.EqualFold(strings.Trim(headers["man"], "\""), "ssdp:discover") {
			continue
		}
		if time.Since(recent[addr]) < 80*time.Millisecond {
			continue
		}
		recent[addr] = time.Now()
		for _, st := range types {
			if headers["st"] != st && headers["st"] != "ssdp:all" {
				continue
			}
			msg := "HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=1800\r\nEXT:\r\nLOCATION: " + m.Base + "/description.xml\r\nST: " + st + "\r\nUSN: " + usn(st) + "\r\nSERVER: Windows/10 UPnP/1.0 ChaZeumNAS/6.3\r\n\r\n"
			_, _ = sender.WriteToUDP([]byte(msg), from)
		}
	}
}
func InterfaceFor(address string) (*net.Interface, netip.Prefix, error) {
	ip, err := netip.ParseAddr(address)
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		return nil, netip.Prefix{}, fmt.Errorf("미디어를 제공할 사설 LAN IPv4를 선택하세요.")
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, netip.Prefix{}, err
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 || strings.HasPrefix(strings.ToUpper(iface.Name), "CZNAS6") {
			continue
		}
		list, _ := iface.Addrs()
		for _, a := range list {
			p, e := netip.ParsePrefix(a.String())
			if e == nil && p.Addr() == ip {
				return &iface, p.Masked(), nil
			}
		}
	}
	return nil, netip.Prefix{}, fmt.Errorf("기존 미디어 LAN 주소를 찾을 수 없습니다. 미디어 서버에서 새로 고침을 누르고 TV가 연결된 주소를 선택해 저장하세요.")
}
func RunMedia(ctx context.Context, feature Feature, ready func()) error {
	iface, prefix, err := InterfaceFor(feature.Address)
	if err != nil {
		return err
	}
	if feature.MediaInterface != "" && feature.MediaInterface != iface.Name || feature.MediaPrefix != "" && feature.MediaPrefix != prefix.String() {
		return fmt.Errorf("미디어 주소의 네트워크가 달라졌습니다. TV가 연결된 LAN 주소를 다시 선택해 저장하세요.")
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort(feature.Address, "17610"))
	if err != nil {
		return err
	}
	defer listener.Close()
	m, err := NewMedia(feature.Folder, "http://"+listener.Addr().String(), prefix)
	if err != nil {
		return err
	}
	defer m.Root.Close()
	c, err := net.ListenMulticastUDP("udp4", iface, &net.UDPAddr{IP: net.ParseIP("239.255.255.250"), Port: 1900})
	if err != nil {
		return err
	}
	defer c.Close()
	derived, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	// A live TCP listener can outlast its interface address, and its HTTP and
	// SSDP access checks both use the prefix captured when the server started.
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-derived.Done():
				return
			case <-ticker.C:
				current, network, err := InterfaceFor(feature.Address)
				if err != nil || current.Index != iface.Index || current.Name != iface.Name || network != prefix {
					cancel(fmt.Errorf("미디어 LAN이 바뀌었습니다. 새로 고침을 누르고 TV가 연결된 주소를 확인하세요."))
					return
				}
			}
		}
	}()
	go m.discovery(derived, c, iface)
	server := &http.Server{Handler: m, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	halted := context.AfterFunc(derived, func() { server.Close() })
	defer halted()
	if ready != nil {
		ready()
	}
	err = server.Serve(listener)
	if err == http.ErrServerClosed {
		if ctx.Err() != nil {
			return nil
		}
		return context.Cause(derived)
	}
	return err
}

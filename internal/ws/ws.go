package ws

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	TextMessage   = 1
	BinaryMessage = 2
	CloseMessage  = 8
	PingMessage   = 9
	PongMessage   = 10
)

const maxMessageSize = 32 << 20

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

var errClosed = errors.New("websocket ditutup")

type Conn struct {
	conn     net.Conn
	br       *bufio.Reader
	wmu      sync.Mutex
	isClient bool
}

func computeAccept(key string) string {
	h := sha1.New()
	h.Write([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func headerContains(h http.Header, name, value string) bool {
	for _, v := range h.Values(name) {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), value) {
				return true
			}
		}
	}
	return false
}

func noProxyMatch(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	np := os.Getenv("NO_PROXY")
	if np == "" {
		np = os.Getenv("no_proxy")
	}
	for _, e := range strings.Split(np, ",") {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		if e == "*" || e == host || strings.HasSuffix(host, "."+strings.TrimPrefix(e, ".")) {
			return true
		}
	}
	return false
}

func proxyURLFor(u *url.URL) *url.URL {
	if noProxyMatch(u.Hostname()) {
		return nil
	}
	name := "HTTP_PROXY"
	if u.Scheme == "wss" {
		name = "HTTPS_PROXY"
	}
	raw := os.Getenv(name)
	if raw == "" {
		raw = os.Getenv(strings.ToLower(name))
	}
	if raw == "" {
		return nil
	}
	pu, err := url.Parse(raw)
	if err != nil || pu.Host == "" {
		return nil
	}
	return pu
}

func dialViaProxy(pu *url.URL, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: 10 * time.Second}
	nc, err := d.Dial("tcp", pu.Host)
	if err != nil {
		return nil, err
	}
	var sb strings.Builder
	sb.WriteString("CONNECT " + addr + " HTTP/1.1\r\n")
	sb.WriteString("Host: " + addr + "\r\n")
	if pu.User != nil {
		pw, _ := pu.User.Password()
		cred := base64.StdEncoding.EncodeToString([]byte(pu.User.Username() + ":" + pw))
		sb.WriteString("Proxy-Authorization: Basic " + cred + "\r\n")
	}
	sb.WriteString("\r\n")
	if _, err := nc.Write([]byte(sb.String())); err != nil {
		nc.Close()
		return nil, err
	}
	br := bufio.NewReader(nc)
	line, err := br.ReadString('\n')
	if err != nil {
		nc.Close()
		return nil, err
	}
	if !strings.Contains(line, " 200") {
		nc.Close()
		return nil, fmt.Errorf("proxy CONNECT gagal: %s", strings.TrimSpace(line))
	}
	for {
		l, err := br.ReadString('\n')
		if err != nil {
			nc.Close()
			return nil, err
		}
		if strings.TrimSpace(l) == "" {
			break
		}
	}
	return nc, nil
}

func Dial(rawurl string, header http.Header) (*Conn, error) {
	u, err := url.Parse(rawurl)
	if err != nil {
		return nil, err
	}
	secure := u.Scheme == "wss"
	if u.Scheme != "ws" && !secure {
		return nil, fmt.Errorf("skema harus ws atau wss")
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if secure {
			port = "443"
		} else {
			port = "80"
		}
	}
	addr := net.JoinHostPort(host, port)
	var nc net.Conn
	if pu := proxyURLFor(u); pu != nil {
		nc, err = dialViaProxy(pu, addr)
		if err != nil {
			return nil, err
		}
	} else {
		d := net.Dialer{Timeout: 10 * time.Second}
		nc, err = d.Dial("tcp", addr)
		if err != nil {
			return nil, err
		}
	}
	if secure {
		tc := tls.Client(nc, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
		_ = tc.SetDeadline(time.Now().Add(15 * time.Second))
		if err := tc.Handshake(); err != nil {
			nc.Close()
			return nil, err
		}
		_ = tc.SetDeadline(time.Time{})
		nc = tc
	}
	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		nc.Close()
		return nil, err
	}
	key := base64.StdEncoding.EncodeToString(keyBytes)
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	var sb strings.Builder
	sb.WriteString("GET " + path + " HTTP/1.1\r\n")
	sb.WriteString("Host: " + u.Host + "\r\n")
	sb.WriteString("Upgrade: websocket\r\n")
	sb.WriteString("Connection: Upgrade\r\n")
	sb.WriteString("Sec-WebSocket-Key: " + key + "\r\n")
	sb.WriteString("Sec-WebSocket-Version: 13\r\n")
	for k, vs := range header {
		for _, v := range vs {
			sb.WriteString(k + ": " + v + "\r\n")
		}
	}
	sb.WriteString("\r\n")
	if _, err := nc.Write([]byte(sb.String())); err != nil {
		nc.Close()
		return nil, err
	}
	br := bufio.NewReader(nc)
	resp, err := http.ReadResponse(br, &http.Request{Method: "GET"})
	if err != nil {
		nc.Close()
		return nil, err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		nc.Close()
		return nil, fmt.Errorf("handshake gagal: %s", resp.Status)
	}
	if resp.Header.Get("Sec-WebSocket-Accept") != computeAccept(key) {
		nc.Close()
		return nil, fmt.Errorf("Sec-WebSocket-Accept tidak cocok")
	}
	return &Conn{conn: nc, br: br, isClient: true}, nil
}

func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	if !headerContains(r.Header, "Upgrade", "websocket") || !headerContains(r.Header, "Connection", "upgrade") {
		return nil, fmt.Errorf("bukan permintaan websocket")
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" {
		return nil, fmt.Errorf("Sec-WebSocket-Key kosong")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, fmt.Errorf("hijack tidak didukung")
	}
	nc, br, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + computeAccept(key) + "\r\n\r\n"
	if _, err := nc.Write([]byte(resp)); err != nil {
		nc.Close()
		return nil, err
	}
	return &Conn{conn: nc, br: br.Reader, isClient: false}, nil
}

func (c *Conn) readFrame() (bool, int, []byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(c.br, head[:]); err != nil {
		return false, 0, nil, err
	}
	fin := head[0]&0x80 != 0
	op := int(head[0] & 0x0F)
	masked := head[1]&0x80 != 0
	ln := int64(head[1] & 0x7F)
	switch ln {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		ln = int64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		ln = int64(binary.BigEndian.Uint64(ext[:]))
	}
	if ln < 0 || ln > maxMessageSize {
		return false, 0, nil, fmt.Errorf("ukuran frame tidak wajar: %d", ln)
	}
	var key [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, key[:]); err != nil {
			return false, 0, nil, err
		}
	}
	payload := make([]byte, ln)
	if ln > 0 {
		if _, err := io.ReadFull(c.br, payload); err != nil {
			return false, 0, nil, err
		}
	}
	if masked {
		for i := range payload {
			payload[i] ^= key[i%4]
		}
	}
	return fin, op, payload, nil
}

func (c *Conn) ReadMessage() (int, []byte, error) {
	var msg []byte
	opcode := BinaryMessage
	for {
		fin, op, payload, err := c.readFrame()
		if err != nil {
			return 0, nil, err
		}
		switch op {
		case PingMessage:
			_ = c.WriteMessage(PongMessage, payload)
			continue
		case PongMessage:
			continue
		case CloseMessage:
			_ = c.WriteMessage(CloseMessage, nil)
			return 0, nil, errClosed
		case TextMessage, BinaryMessage:
			opcode = op
			msg = append(msg, payload...)
			if fin {
				return opcode, msg, nil
			}
		case 0:
			msg = append(msg, payload...)
			if fin {
				return opcode, msg, nil
			}
		default:
			return 0, nil, fmt.Errorf("opcode tidak dikenal: %d", op)
		}
	}
}

func (c *Conn) WriteMessage(mt int, data []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	n := len(data)
	head := make([]byte, 0, 14)
	head = append(head, 0x80|byte(mt))
	maskBit := byte(0)
	if c.isClient {
		maskBit = 0x80
	}
	switch {
	case n < 126:
		head = append(head, maskBit|byte(n))
	case n <= 0xFFFF:
		head = append(head, maskBit|126, byte(n>>8), byte(n))
	default:
		head = append(head, maskBit|127)
		var lb [8]byte
		binary.BigEndian.PutUint64(lb[:], uint64(n))
		head = append(head, lb[:]...)
	}
	if c.isClient {
		var key [4]byte
		if _, err := rand.Read(key[:]); err != nil {
			return err
		}
		head = append(head, key[:]...)
		masked := make([]byte, n)
		for i := range data {
			masked[i] = data[i] ^ key[i%4]
		}
		data = masked
	}
	if _, err := c.conn.Write(head); err != nil {
		return err
	}
	if n > 0 {
		if _, err := c.conn.Write(data); err != nil {
			return err
		}
	}
	return nil
}

func (c *Conn) Close() error {
	return c.conn.Close()
}

func (c *Conn) RemoteAddr() net.Addr {
	return c.conn.RemoteAddr()
}

func IsClosed(err error) bool {
	return errors.Is(err, errClosed)
}

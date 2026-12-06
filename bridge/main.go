package main

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"muse-laptop-agent-v2/internal/proto"
	"muse-laptop-agent-v2/internal/ws"
)

type cmdResult struct {
	ok  bool
	err string
}

type bridge struct {
	token     string
	relayURL  string
	mu        sync.Mutex
	conn      *ws.Conn
	agentOK   bool
	frame     []byte
	frameSeq  uint64
	frameTime time.Time
	pendMu    sync.Mutex
	pending   map[int64]chan cmdResult
	nextID    int64
}

func (b *bridge) setFrame(jpg []byte) {
	b.mu.Lock()
	b.frame = jpg
	b.frameTime = time.Now()
	b.frameSeq++
	b.mu.Unlock()
}

func (b *bridge) getFrame() ([]byte, uint64, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.frame) == 0 {
		return nil, 0, false
	}
	return b.frame, b.frameSeq, true
}

func (b *bridge) setAgent(ok bool) {
	b.mu.Lock()
	b.agentOK = ok
	b.mu.Unlock()
}

func (b *bridge) isAgentConnected() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.agentOK && b.conn != nil
}

func (b *bridge) setConn(c *ws.Conn) {
	b.mu.Lock()
	b.conn = c
	b.mu.Unlock()
}

func (b *bridge) getConn() *ws.Conn {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.conn
}

func (b *bridge) failPending(errMsg string) {
	b.pendMu.Lock()
	for id, ch := range b.pending {
		select {
		case ch <- cmdResult{ok: false, err: errMsg}:
		default:
		}
		delete(b.pending, id)
	}
	b.pendMu.Unlock()
}

func (b *bridge) runWS() {
	backoff := time.Second
	for {
		header := http.Header{}
		header.Set("X-Agent-Token", b.token)
		c, err := ws.Dial(b.relayURL, header)
		if err != nil {
			log.Printf("dial relay gagal: %v (coba lagi %v)", err, backoff)
			time.Sleep(backoff)
			if backoff < 30*time.Second {
				backoff *= 2
				if backoff > 30*time.Second {
					backoff = 30 * time.Second
				}
			}
			continue
		}
		backoff = time.Second
		b.setConn(c)
		hello, _ := json.Marshal(proto.Envelope{T: proto.MsgHello, Role: "controller", Version: proto.Version})
		_ = c.WriteMessage(ws.TextMessage, hello)
		log.Printf("terhubung ke relay")
		for {
			_, data, err := c.ReadMessage()
			if err != nil {
				break
			}
			var env proto.Envelope
			if err := json.Unmarshal(data, &env); err != nil {
				continue
			}
			switch env.T {
			case proto.MsgFrame:
				jpg, err := base64.StdEncoding.DecodeString(env.Data)
				if err == nil && len(jpg) > 0 {
					b.setFrame(jpg)
				}
			case proto.MsgAck:
				b.pendMu.Lock()
				ch, ok := b.pending[env.ID]
				if ok {
					delete(b.pending, env.ID)
				}
				b.pendMu.Unlock()
				if ok {
					select {
					case ch <- cmdResult{ok: env.OK, err: env.Error}:
					default:
					}
				}
			case proto.MsgAgent:
				b.setAgent(env.Connected)
				log.Printf("status agent: terhubung=%v", env.Connected)
			}
		}
		b.setConn(nil)
		b.setAgent(false)
		b.failPending("koneksi relay terputus")
		_ = c.Close()
		log.Printf("terputus dari relay, reconnect...")
		time.Sleep(time.Second)
	}
}

func (b *bridge) sendCmd(env proto.Envelope) cmdResult {
	c := b.getConn()
	if c == nil || !b.isAgentConnected() {
		return cmdResult{ok: false, err: "agent tidak terhubung"}
	}
	id := atomic.AddInt64(&b.nextID, 1)
	env.T = proto.MsgCmd
	env.ID = id
	data, err := json.Marshal(env)
	if err != nil {
		return cmdResult{ok: false, err: err.Error()}
	}
	ch := make(chan cmdResult, 1)
	b.pendMu.Lock()
	b.pending[id] = ch
	b.pendMu.Unlock()
	if err := c.WriteMessage(ws.TextMessage, data); err != nil {
		b.pendMu.Lock()
		delete(b.pending, id)
		b.pendMu.Unlock()
		return cmdResult{ok: false, err: err.Error()}
	}
	select {
	case res := <-ch:
		return res
	case <-time.After(8 * time.Second):
		b.pendMu.Lock()
		delete(b.pending, id)
		b.pendMu.Unlock()
		return cmdResult{ok: false, err: "timeout menunggu jawaban agent"}
	}
}

type resp struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, resp{OK: false, Error: msg})
}

func postCmd(b *bridge, action string, build func(*proto.Envelope, []byte) bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			fail(w, http.StatusMethodNotAllowed, "metode harus POST")
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			fail(w, http.StatusBadRequest, "body tidak bisa dibaca")
			return
		}
		env := proto.Envelope{Action: action}
		if !build(&env, raw) {
			fail(w, http.StatusBadRequest, "body tidak valid")
			return
		}
		res := b.sendCmd(env)
		if !res.ok {
			fail(w, http.StatusBadGateway, res.err)
			return
		}
		writeJSON(w, http.StatusOK, resp{OK: true})
	}
}

func main() {
	token := os.Getenv("BRIDGE_TOKEN")
	if token == "" {
		token = os.Getenv("MUSE_AGENT_TOKEN")
	}
	if token == "" {
		log.Fatal("BRIDGE_TOKEN wajib diisi")
	}
	relayURL := os.Getenv("BRIDGE_RELAY")
	if relayURL == "" {
		relayURL = "wss://DOMAIN-KAMU/agent?role=controller"
	}
	addr := os.Getenv("BRIDGE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:18741"
	}
	b := &bridge{token: token, relayURL: relayURL, pending: make(map[int64]chan cmdResult)}
	go b.runWS()
	authed := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			got := r.Header.Get("X-Agent-Token")
			if len(got) != len(token) || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
				fail(w, http.StatusUnauthorized, "token tidak valid")
				return
			}
			next(w, r)
		}
	}
	logged := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			next(w, r)
			log.Printf("%s %s", r.Method, r.URL.Path)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", logged(authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			fail(w, http.StatusMethodNotAllowed, "metode harus GET")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": proto.Version, "agent_connected": b.isAgentConnected()})
	})))
	mux.HandleFunc("/screenshot", logged(authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			fail(w, http.StatusMethodNotAllowed, "metode harus GET")
			return
		}
		jpg, _, ok := b.getFrame()
		if !ok {
			fail(w, http.StatusServiceUnavailable, "belum ada frame dari agent")
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", strconv.Itoa(len(jpg)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(jpg)
	})))
	mux.HandleFunc("/stream", logged(authed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			fail(w, http.StatusMethodNotAllowed, "metode harus GET")
			return
		}
		fl, ok := w.(http.Flusher)
		if !ok {
			fail(w, http.StatusInternalServerError, "streaming tidak didukung")
			return
		}
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		fl.Flush()
		var lastSeq uint64
		for {
			jpg, seq, ok := b.getFrame()
			if !ok {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(200 * time.Millisecond):
				}
				continue
			}
			if seq == lastSeq {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(100 * time.Millisecond):
				}
				continue
			}
			lastSeq = seq
			if _, err := fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(jpg)); err != nil {
				return
			}
			if _, err := w.Write(jpg); err != nil {
				return
			}
			if _, err := w.Write([]byte("\r\n")); err != nil {
				return
			}
			fl.Flush()
		}
	})))
	mux.HandleFunc("/mouse/move", logged(authed(postCmd(b, proto.ActionMouseMove, func(env *proto.Envelope, raw []byte) bool {
		var body struct {
			X int `json:"x"`
			Y int `json:"y"`
		}
		if json.Unmarshal(raw, &body) != nil {
			return false
		}
		env.X, env.Y = body.X, body.Y
		return true
	}))))
	mux.HandleFunc("/mouse/click", logged(authed(postCmd(b, proto.ActionMouseClick, func(env *proto.Envelope, raw []byte) bool {
		var body struct {
			X      int    `json:"x"`
			Y      int    `json:"y"`
			Button string `json:"button"`
		}
		if json.Unmarshal(raw, &body) != nil {
			return false
		}
		if body.Button != "left" && body.Button != "right" && body.Button != "middle" {
			return false
		}
		env.X, env.Y, env.Button = body.X, body.Y, body.Button
		return true
	}))))
	mux.HandleFunc("/mouse/scroll", logged(authed(postCmd(b, proto.ActionMouseScroll, func(env *proto.Envelope, raw []byte) bool {
		var body struct {
			Dx int `json:"dx"`
			Dy int `json:"dy"`
		}
		if json.Unmarshal(raw, &body) != nil {
			return false
		}
		env.Dx, env.Dy = body.Dx, body.Dy
		return true
	}))))
	mux.HandleFunc("/key/type", logged(authed(postCmd(b, proto.ActionKeyType, func(env *proto.Envelope, raw []byte) bool {
		var body struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &body) != nil || body.Text == "" {
			return false
		}
		env.Text = body.Text
		return true
	}))))
	mux.HandleFunc("/key/press", logged(authed(postCmd(b, proto.ActionKeyPress, func(env *proto.Envelope, raw []byte) bool {
		var body struct {
			Key string `json:"key"`
		}
		if json.Unmarshal(raw, &body) != nil || strings.TrimSpace(body.Key) == "" {
			return false
		}
		env.Key = body.Key
		return true
	}))))
	log.Printf("muse laptop bridge v%s mendengarkan di %s (relay %s)", proto.Version, addr, relayURL)
	log.Fatal(http.ListenAndServe(addr, mux))
}

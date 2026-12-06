package main

import (
	"crypto/subtle"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sync"

	"muse-laptop-agent-v2/internal/proto"
	"muse-laptop-agent-v2/internal/ws"
)

type peer struct {
	conn *ws.Conn
	role string
}

type hub struct {
	mu         sync.Mutex
	agent      *peer
	controller *peer
}

func (h *hub) set(role string, p *peer) *peer {
	h.mu.Lock()
	defer h.mu.Unlock()
	var old *peer
	if role == "agent" {
		old = h.agent
		h.agent = p
	} else {
		old = h.controller
		h.controller = p
	}
	return old
}

func (h *hub) get(role string) *peer {
	h.mu.Lock()
	defer h.mu.Unlock()
	if role == "agent" {
		return h.agent
	}
	return h.controller
}

func (h *hub) clear(role string, p *peer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if role == "agent" && h.agent == p {
		h.agent = nil
	} else if role == "controller" && h.controller == p {
		h.controller = nil
	}
}

func (h *hub) notifyAgentStatus() {
	ctl := h.get("controller")
	ag := h.get("agent")
	if ctl == nil {
		return
	}
	data, _ := json.Marshal(proto.Envelope{T: proto.MsgAgent, Connected: ag != nil})
	_ = ctl.conn.WriteMessage(ws.TextMessage, data)
}

func main() {
	token := os.Getenv("RELAY_TOKEN")
	if token == "" {
		log.Fatal("RELAY_TOKEN wajib diisi")
	}
	addr := os.Getenv("RELAY_ADDR")
	if addr == "" {
		addr = "127.0.0.1:18081"
	}
	h := &hub{}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "version": proto.Version})
	})
	mux.HandleFunc("/agent", func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-Agent-Token")
		if len(got) != len(token) || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			http.Error(w, "token tidak valid", http.StatusUnauthorized)
			return
		}
		role := r.URL.Query().Get("role")
		if role != "agent" && role != "controller" {
			http.Error(w, "role harus agent atau controller", http.StatusBadRequest)
			return
		}
		c, err := ws.Upgrade(w, r)
		if err != nil {
			log.Printf("upgrade gagal (%s): %v", r.RemoteAddr, err)
			return
		}
		p := &peer{conn: c, role: role}
		if old := h.set(role, p); old != nil {
			log.Printf("koneksi %s lama diganti oleh %s", role, r.RemoteAddr)
			_ = old.conn.Close()
		}
		log.Printf("%s terhubung dari %s", role, r.RemoteAddr)
		h.notifyAgentStatus()
		other := "controller"
		if role == "controller" {
			other = "agent"
		}
		for {
			_, data, err := c.ReadMessage()
			if err != nil {
				break
			}
			dst := h.get(other)
			if dst == nil {
				if role == "controller" {
					var env proto.Envelope
					if json.Unmarshal(data, &env) == nil && env.T == proto.MsgCmd {
						ack, _ := json.Marshal(proto.Envelope{T: proto.MsgAck, ID: env.ID, OK: false, Error: "agent tidak terhubung"})
						_ = c.WriteMessage(ws.TextMessage, ack)
					}
				}
				continue
			}
			if err := dst.conn.WriteMessage(ws.TextMessage, data); err != nil {
				h.clear(other, dst)
			}
		}
		h.clear(role, p)
		_ = c.Close()
		log.Printf("%s terputus (%s)", role, r.RemoteAddr)
		if role == "agent" {
			h.notifyAgentStatus()
		}
	})
	log.Printf("muse laptop relay v%s mendengarkan di %s", proto.Version, addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

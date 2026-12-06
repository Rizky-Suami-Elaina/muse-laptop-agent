package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"muse-laptop-agent-v2/internal/proto"
	"muse-laptop-agent-v2/internal/ws"
)

const tokenLen = 32

const tokenAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

var token string

func genToken(n int) (string, error) {
	b := make([]byte, n)
	for i := range b {
		v, err := rand.Int(rand.Reader, big.NewInt(int64(len(tokenAlphabet))))
		if err != nil {
			return "", err
		}
		b[i] = tokenAlphabet[v.Int64()]
	}
	return string(b), nil
}

func loadToken() string {
	if t := os.Getenv("MUSE_AGENT_TOKEN"); t != "" {
		return t
	}
	exe, err := os.Executable()
	if err == nil {
		path := filepath.Join(filepath.Dir(exe), "token.txt")
		if data, err := os.ReadFile(path); err == nil {
			if t := strings.TrimSpace(string(data)); len(t) >= 16 {
				return t
			}
		}
		if t, err := genToken(tokenLen); err == nil {
			_ = os.WriteFile(path, []byte(t+"\n"), 0600)
			return t
		}
	}
	t, _ := genToken(tokenLen)
	return t
}

func checkXY(x, y int) error {
	w, h := screenSize()
	if x < 0 || x >= w || y < 0 || y >= h {
		return fmt.Errorf("koordinat di luar layar (0-%d, 0-%d)", w-1, h-1)
	}
	return nil
}

func executeCmd(env proto.Envelope) error {
	switch env.Action {
	case proto.ActionMouseMove:
		if err := checkXY(env.X, env.Y); err != nil {
			return err
		}
		return doMouseMove(env.X, env.Y)
	case proto.ActionMouseClick:
		if err := checkXY(env.X, env.Y); err != nil {
			return err
		}
		return doMouseClick(env.X, env.Y, env.Button)
	case proto.ActionMouseScroll:
		return doMouseScroll(env.Dx, env.Dy)
	case proto.ActionKeyType:
		if env.Text == "" {
			return fmt.Errorf("text tidak boleh kosong")
		}
		return doKeyType(env.Text)
	case proto.ActionKeyPress:
		if strings.TrimSpace(env.Key) == "" {
			return fmt.Errorf("key tidak boleh kosong")
		}
		return doKeyPress(env.Key)
	default:
		return fmt.Errorf("action tidak dikenal: %s", env.Action)
	}
}

func streamLoop(c *ws.Conn, done <-chan struct{}, wg *sync.WaitGroup) {
	defer wg.Done()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	var lastSent []byte
	var lastSentAt time.Time
	failStreak := 0
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
		}
		jpg, err := captureJPEG(60, 960)
		if err != nil {
			failStreak++
			if failStreak == 1 || failStreak%50 == 0 {
				log.Printf("capture gagal (%v), coba ke-%d", err, failStreak)
			}
			continue
		}
		failStreak = 0
		if len(lastSent) > 0 && bytes.Equal(jpg, lastSent) {
			if time.Since(lastSentAt) < time.Second {
				continue
			}
		}
		data, _ := json.Marshal(proto.Envelope{T: proto.MsgFrame, Data: base64.StdEncoding.EncodeToString(jpg)})
		if err := c.WriteMessage(ws.TextMessage, data); err != nil {
			return
		}
		lastSent = jpg
		lastSentAt = time.Now()
	}
}

func main() {
	initPlatform()
	token = loadToken()
	relayURL := os.Getenv("MUSE_AGENT_RELAY")
	if relayURL == "" {
		relayURL = "wss://DOMAIN-KAMU/agent?role=agent"
	}
	log.Printf("Muse Laptop Agent v%s", proto.Version)
	log.Printf("Relay: %s", relayURL)
	log.Printf("Token tersimpan di token.txt di sebelah file .exe (jangan dibagikan sembarangan)")
	if !isElevated() {
		log.Printf("PERINGATAN: program tidak jalan sebagai Administrator - klik/ketik bisa ditolak jendela yang jalan sebagai admin (mis. Excel admin, dialog UAC). Jalankan .exe sebagai Administrator.")
	}
	backoff := time.Second
	for {
		header := http.Header{}
		header.Set("X-Agent-Token", token)
		c, err := ws.Dial(relayURL, header)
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
		log.Printf("terhubung ke relay, mulai streaming layar")
		hello, _ := json.Marshal(proto.Envelope{T: proto.MsgHello, Role: "agent", Version: proto.Version})
		_ = c.WriteMessage(ws.TextMessage, hello)
		done := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go streamLoop(c, done, &wg)
		readErr := false
		for {
			_, data, err := c.ReadMessage()
			if err != nil {
				readErr = true
				break
			}
			var env proto.Envelope
			if err := json.Unmarshal(data, &env); err != nil {
				continue
			}
			if env.T != proto.MsgCmd {
				continue
			}
			err = executeCmd(env)
			ack := proto.Envelope{T: proto.MsgAck, ID: env.ID, OK: err == nil}
			if err != nil {
				ack.Error = err.Error()
			}
			ackData, _ := json.Marshal(ack)
			if werr := c.WriteMessage(ws.TextMessage, ackData); werr != nil {
				readErr = true
				break
			}
		}
		close(done)
		wg.Wait()
		_ = c.Close()
		if readErr {
			log.Printf("terputus dari relay, reconnect...")
		}
		time.Sleep(time.Second)
	}
}

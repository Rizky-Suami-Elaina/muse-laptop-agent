package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"log"
	"net/http"
	"os"
	"time"

	"muse-laptop-agent-v2/internal/proto"
	"muse-laptop-agent-v2/internal/ws"
)

func makeTestJPEG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 255 / 320), uint8(y * 255 / 180), 128, 255})
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 75})
	return buf.Bytes()
}

func main() {
	relayURL := os.Getenv("MOCK_RELAY")
	if relayURL == "" {
		relayURL = "ws://127.0.0.1:18081/agent?role=agent"
	}
	token := os.Getenv("MOCK_TOKEN")
	if token == "" {
		token = "TESTTOKEN123"
	}
	header := http.Header{}
	header.Set("X-Agent-Token", token)
	c, err := ws.Dial(relayURL, header)
	if err != nil {
		log.Fatalf("dial gagal: %v", err)
	}
	log.Printf("mock agent terhubung ke %s", relayURL)
	hello, _ := json.Marshal(proto.Envelope{T: proto.MsgHello, Role: "agent", Version: proto.Version})
	_ = c.WriteMessage(ws.TextMessage, hello)
	jpg := makeTestJPEG()
	frameData, _ := json.Marshal(proto.Envelope{T: proto.MsgFrame, Data: base64.StdEncoding.EncodeToString(jpg)})
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			if err := c.WriteMessage(ws.TextMessage, frameData); err != nil {
				return
			}
		}
	}()
	for {
		_, data, err := c.ReadMessage()
		if err != nil {
			log.Fatalf("baca gagal: %v", err)
		}
		var env proto.Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		if env.T != proto.MsgCmd {
			continue
		}
		log.Printf("perintah diterima: id=%d action=%s x=%d y=%d button=%s text=%q key=%q", env.ID, env.Action, env.X, env.Y, env.Button, env.Text, env.Key)
		ack, _ := json.Marshal(proto.Envelope{T: proto.MsgAck, ID: env.ID, OK: true})
		if err := c.WriteMessage(ws.TextMessage, ack); err != nil {
			log.Fatalf("kirim ack gagal: %v", err)
		}
	}
}

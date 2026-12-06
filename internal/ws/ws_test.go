package ws

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func startEchoServer(t *testing.T, addr string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		c, err := Upgrade(w, r)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			mt, data, err := c.ReadMessage()
			if err != nil {
				return
			}
			if err := c.WriteMessage(mt, data); err != nil {
				return
			}
		}
	})
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("listen gagal: %v", err)
	}
	go http.Serve(ln, mux)
}

func startConnectProxy(t *testing.T, addr string) {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("listen proxy gagal: %v", err)
	}
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				line, err := br.ReadString('\n')
				if err != nil {
					return
				}
				parts := strings.Split(strings.TrimSpace(line), " ")
				if len(parts) < 2 || parts[0] != "CONNECT" {
					return
				}
				target := parts[1]
				for {
					l, err := br.ReadString('\n')
					if err != nil || strings.TrimSpace(l) == "" {
						break
					}
				}
				tc, err := net.DialTimeout("tcp", target, 5*time.Second)
				if err != nil {
					fmt.Fprintf(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
					return
				}
				defer tc.Close()
				fmt.Fprintf(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
				done := make(chan struct{}, 2)
				go func() {
					io.Copy(tc, br)
					done <- struct{}{}
				}()
				go func() {
					io.Copy(c, tc)
					done <- struct{}{}
				}()
				<-done
			}(nc)
		}
	}()
}

func TestDialDirect(t *testing.T) {
	startEchoServer(t, "127.0.0.1:18091")
	time.Sleep(200 * time.Millisecond)
	c, err := Dial("ws://127.0.0.1:18091/echo", nil)
	if err != nil {
		t.Fatalf("dial gagal: %v", err)
	}
	defer c.Close()
	msg := []byte("halo relay")
	if err := c.WriteMessage(TextMessage, msg); err != nil {
		t.Fatalf("write gagal: %v", err)
	}
	mt, data, err := c.ReadMessage()
	if err != nil {
		t.Fatalf("read gagal: %v", err)
	}
	if mt != TextMessage || !bytes.Equal(data, msg) {
		t.Fatalf("echo tidak cocok: mt=%d data=%q", mt, data)
	}
	big := bytes.Repeat([]byte("x"), 200000)
	if err := c.WriteMessage(BinaryMessage, big); err != nil {
		t.Fatalf("write besar gagal: %v", err)
	}
	mt, data, err = c.ReadMessage()
	if err != nil {
		t.Fatalf("read besar gagal: %v", err)
	}
	if mt != BinaryMessage || !bytes.Equal(data, big) {
		t.Fatalf("echo besar tidak cocok: mt=%d len=%d", mt, len(data))
	}
}

func TestDialViaProxy(t *testing.T) {
	startEchoServer(t, "127.0.0.2:18092")
	startConnectProxy(t, "127.0.0.1:18093")
	time.Sleep(200 * time.Millisecond)
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:18093")
	t.Setenv("http_proxy", "http://127.0.0.1:18093")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:18093")
	t.Setenv("https_proxy", "http://127.0.0.1:18093")
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	os.Unsetenv("NO_PROXY")
	os.Unsetenv("no_proxy")
	c, err := Dial("ws://127.0.0.2:18092/echo", nil)
	if err != nil {
		t.Fatalf("dial via proxy gagal: %v", err)
	}
	defer c.Close()
	msg := []byte("lewat proxy")
	if err := c.WriteMessage(TextMessage, msg); err != nil {
		t.Fatalf("write gagal: %v", err)
	}
	_, data, err := c.ReadMessage()
	if err != nil {
		t.Fatalf("read gagal: %v", err)
	}
	if !bytes.Equal(data, msg) {
		t.Fatalf("echo via proxy tidak cocok: %q", data)
	}
}

func TestUpgradeRejectsPlainHTTP(t *testing.T) {
	startEchoServer(t, "127.0.0.1:18094")
	time.Sleep(200 * time.Millisecond)
	resp, err := http.Get("http://127.0.0.1:18094/echo")
	if err != nil {
		t.Fatalf("get gagal: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusSwitchingProtocols {
		t.Fatalf("upgrade tanpa header websocket tidak boleh 101")
	}
}

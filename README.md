# Muse Laptop Agent

Kendalikan laptop Windows dari jarak jauh lewat relay WebSocket di VPS — tanpa perlu IP publik, tanpa buka port, tanpa Tailscale. Laptop dan pengendali sama-sama konek keluar ke VPS, jadi keduanya bisa saling terhubung lewat relay.

```
Laptop (Windows, agent .exe) ──wss──> VPS :443 ──> relay :18081
                                            │
Komputer pengendali (bridge :18741) ──wss──> VPS :443 ──> relay :18081
```

## Komponen

| Komponen | File | Jalan di | Tugas |
|---|---|---|---|
| Agent | `build/muse-laptop-agent-0.2.2.exe` | Laptop Windows | Dial wss ke relay, kirim frame layar, jalankan perintah mouse/keyboard |
| Relay | `build/muse-laptop-relay` | VPS (systemd) | Pasangkan 1 agent + 1 controller, teruskan frame dan perintah, cek token |
| Bridge | `build/muse-laptop-bridge` | Komputer pengendali | Client WebSocket ke relay + HTTP API lokal |
| Proxy | `proxy/ws-ssh-proxy.py` | VPS | Teruskan path `/agent` ke relay (dan `/` ke SSH VPN bila dipakai) |

Semua kode Go memakai stdlib saja (tanpa dependensi luar).

## Syarat

- **Laptop:** Windows 10/11, jalankan agent sebagai Administrator (wajib, supaya input bisa masuk ke jendela yang jalan sebagai admin).
- **VPS:** Ubuntu/Debian, domain yang mengarah ke VPS, port 443 terbuka.
- **Pengendali:** komputer yang bisa menjalankan bridge (Linux/macOS/Windows) dan mengakses internet.
- **Token:** satu token rahasia yang sama untuk agent, relay, dan bridge. Token dibuat otomatis oleh agent dan disimpan di `token.txt` di sebelah file `.exe`. **Jangan bagikan token ke sembarang orang — siapa pun yang pegang token bisa mengendalikan laptop sepenuhnya.**

## Cara pasang

### 1. Relay di VPS (sekali jalan)

Jalankan `relay-setup-once.sh` di VPS sebagai root. Isi dulu `DOMAIN` (domain kamu) dan `TOKEN` (token dari `token.txt` laptop) di dalam script. Script ini memasang relay (systemd), nginx + sertifikat TLS (certbot), dan proxy `/agent` ke relay.

```bash
DOMAIN="domain-kamu.com" TOKEN="token-dari-token.txt" bash relay-setup-once.sh
```

Lihat `DEPLOY.md` untuk pemasangan manual.

### 2. Agent di laptop Windows

Jalankan `build/muse-laptop-agent-0.2.2.exe` sebagai Administrator (klik kanan → Run as administrator). Saat pertama jalan, token dibuat dan disimpan di `token.txt` di sebelah `.exe`. Console menampilkan status koneksi ke relay.

Variabel opsional:
- `MUSE_AGENT_TOKEN` — override token.
- `MUSE_AGENT_RELAY` — override URL relay (default `wss://DOMAIN/agent?role=agent`, ganti DOMAIN dengan domain kamu).

### 3. Bridge di komputer pengendali

```bash
BRIDGE_TOKEN=<token> BRIDGE_RELAY=wss://DOMAIN/agent?role=controller BRIDGE_ADDR=127.0.0.1:18741 ./build/muse-laptop-bridge
```

Ganti `<token>` dengan token yang sama, dan `DOMAIN` dengan domain kamu. Bridge menyediakan HTTP API lokal di `http://127.0.0.1:18741`.

## Cara pakai (HTTP API bridge)

Semua request butuh header `X-Agent-Token: <token>`.

| Method | Endpoint | Keterangan |
|---|---|---|
| GET | `/health` | Status, `{"ok":true,"agent_connected":true}` |
| GET | `/screenshot` | Frame layar terbaru (JPEG) |
| GET | `/stream` | MJPEG stream |
| POST | `/mouse/move` | `{"x":100,"y":200}` |
| POST | `/mouse/click` | `{"x":100,"y":200,"button":"left"}` |
| POST | `/mouse/scroll` | `{"dy":3}` (positif = ke atas) |
| POST | `/key/type` | `{"text":"halo"}` |
| POST | `/key/press` | `{"key":"ctrl+a"}` |

Contoh:

```bash
curl -H "X-Agent-Token: <token>" http://127.0.0.1:18741/health
curl -H "X-Agent-Token: <token>" http://127.0.0.1:18741/screenshot -o layar.jpg
curl -H "X-Agent-Token: <token>" -H "Content-Type: application/json" \
  -d '{"text":"halo"}' http://127.0.0.1:18741/key/type
```

## Syarat AI untuk menggunakan relay

Relay ini bisa dipakai oleh AI lain, **bukan hanya Muse**. Syaratnya:

1. **AI harus bisa menjalankan perintah dan mengirim request HTTP.** AI chat biasa (misal Gemini di chat) tidak bisa, karena tidak punya alat untuk mengakses HTTP dan tidak bisa menjangkau alamat lokal. Yang bisa adalah AI dengan kemampuan tool-use / coding agent yang berjalan di komputer dan bisa mengakses jaringan.
2. **AI harus memegang token yang sama** (`X-Agent-Token`). Token ini kunci akses ke relay. Pemilik yang memberikan token ke AI tersebut.
3. **AI harus mengikuti protokol bridge** (endpoint dan format JSON di atas) dan aturan batasannya. Panduan lengkap untuk AI ada di `AI-USAGE.md` — berikan file itu ke AI yang akan memakai relay.

**Peringatan keamanan:** siapa pun (manusia atau AI) yang memegang token bisa melihat layar dan mengendalikan laptop sepenuhnya. Berikan token hanya ke AI yang kamu percayai, dan ganti token kalau sudah tidak dipakai (hapus `token.txt` lalu jalankan ulang agent untuk membuat token baru).

## Membangun dari source

Butuh Go 1.23 atau lebih baru, dari folder repo ini:

```bash
go vet ./...
GOOS=windows go vet ./agent
GOOS=linux go build -trimpath -ldflags="-s -w" -o build/muse-laptop-relay ./relay
GOOS=linux go build -trimpath -ldflags="-s -w" -o build/muse-laptop-bridge ./bridge
GOOS=windows go build -trimpath -ldflags="-s -w" -o build/muse-laptop-agent-0.2.2.exe ./agent
go test ./internal/ws/ -v
```

## Batasan yang diketahui

- Hanya monitor utama yang ditangkap.
- Kursor mouse tidak terlihat di frame.
- Input tidak masuk ke jendela UAC dan jendela yang integritasnya lebih tinggi dari agent — jalankan agent sebagai Administrator.
- Relay hanya memasangkan 1 agent + 1 controller. Controller kedua yang konek akan menggantikan controller pertama.
- `/key/type` tidak bisa mengirim tanda petik tunggal (`'`) dan bintang (`*`).
- Klik mouse tidak berfungsi di dalam Chrome — pakai keyboard (Tab, Enter, panah).

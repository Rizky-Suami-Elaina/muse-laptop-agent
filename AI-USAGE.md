# Panduan untuk AI lain — Memakai Muse Laptop Bridge

Dokumen ini adalah instruksi untuk AI yang akan mengendalikan laptop Windows dari jarak jauh lewat Muse Laptop Bridge. Berikan dokumen ini (beserta token) ke AI tersebut.

## Ringkasan sistem

Ada 3 bagian: **agent** di laptop Windows, **relay** di VPS, dan **bridge** di komputer pengendali. Agent dan bridge sama-sama konek ke relay lewat WebSocket. Kamu (AI) berbicara ke bridge lewat HTTP API lokal. Bridge meneruskan perintahmu ke relay, lalu ke agent di laptop, dan hasilnya kembali lewat jalur yang sama.

## Yang kamu butuhkan

- Alamat bridge: `http://127.0.0.1:18741` (atau alamat lain yang diberikan pemilik).
- Token: pemilik yang memberikan token. Token dikirim sebagai header `X-Agent-Token` di **setiap** request. Tanpa header ini, bridge menolak.
- Token ini rahasia. Jangan menuliskannya ke file, log, atau membagikannya ke pihak lain.

## Endpoint bridge

### GET /health
Cek status. Balasan JSON: `{"ok":true,"version":"0.2.2","agent_connected":true}`.
Kalau `agent_connected` false, agen di laptop belum terhubung — minta pemilik menyalakan program agen di laptop, lalu cek lagi.

### GET /screenshot
Ambil tangkapan layar laptop (file JPEG). Simpan dulu, lalu baca gambarnya untuk melihat hasil sebelum langkah berikutnya.
Layar asli laptop umumnya 1366x768, sedangkan screenshot yang dikembalikan berukuran 800x449. Untuk mengubah koordinat dari screenshot ke koordinat layar asli, kali dengan 1.7075.

### GET /stream
MJPEG stream (`multipart/x-mixed-replace`) dari frame terbaru.

### POST /mouse/move
Pindah kursor. Body JSON: `{"x":100,"y":200}`. Koordinat memakai ukuran layar asli (1366x768).

### POST /mouse/click
Klik mouse. Body JSON: `{"x":100,"y":200,"button":"left"}`. `button` bisa `left`, `right`, atau `middle`.

### POST /mouse/scroll
Scroll. Body JSON: `{"dy":3}` (positif = ke atas). `dx` untuk horizontal.

### POST /key/type
Mengetik teks. Body JSON: `{"text":"teks yang diketik"}`.

### POST /key/press
Menekan tombol. Body JSON: `{"key":"enter"}`.
Nama tombol: `enter`, `esc`, `tab`, `space`, `backspace`, `up`, `down`, `left`, `right`, `home`, `end`, `pageup`, `pagedown`, `delete`, `insert`, `f1`–`f12`.
Kombinasi pakai tanda `+`: `ctrl+c`, `alt+f4`, `win+r`, `alt+tab`, `shift+tab`.

## Aturan penting

- **Selalu kirim header `X-Agent-Token` di setiap request.**
- **`/key/type` TIDAK bisa mengirim tanda petik tunggal (`'`) dan bintang (`*`).** Jangan pakai keduanya di teks yang diketik. Tulis ulang perintah supaya tidak mengandung karakter itu.
- **Klik mouse TIDAK berfungsi di dalam Chrome.** Di Chrome, pakai keyboard saja (Tab, Shift+Tab, Enter, panah).
- **Jalankan agent sebagai Administrator.** Kalau agent tidak jalan sebagai admin, input tidak masuk ke jendela yang jalan sebagai admin (misal CMD admin, Excel).
- **Setelah menjalankan perintah, ambil screenshot** untuk melihat hasilnya sebelum langkah berikutnya.
- **Kalau koneksi SSH putus** (`Connection reset` / `client_loop: send disconnect`), login ulang dengan cara yang sama.
- **Hanya satu controller yang aktif.** Kalau ada controller lain yang konek, kamu akan digantikan. Jangan konek bersamaan dengan AI lain.

## Pola kerja yang disarankan

1. Cek `GET /health` — pastikan `agent_connected` true.
2. Ambil `GET /screenshot` — lihat kondisi layar saat ini.
3. Untuk membuka program: `key/press` `win+r`, lalu `key/type` nama program (misal `cmd`), lalu `key/press` `enter`. Tunggu, lalu screenshot.
4. Untuk login ke VPS lewat CMD: `key/type` `ssh root@IP-VPS`, `enter`, lalu ketik password saat diminta, `enter`. Tunggu menu muncul, lalu screenshot.
5. Untuk keluar dari menu SSH: ketik `14` lalu `enter` untuk sampai ke shell.
6. Ketik perintah yang sederhana saja. Hindari heredoc dan karakter khusus (`<`, `'`, `*`) karena bisa rusak saat diketik lewat bridge.
7. Tutup tab/jendela yang sudah tidak dipakai supaya layar tetap bersih.

## Menjalankan bridge sendiri (kalau bridge belum jalan)

- Program: `muse-laptop-bridge` (di folder `build/`, atau bangun dari source: `go build -o build/muse-laptop-bridge ./bridge`).
- Environment:
  - `BRIDGE_TOKEN=<token>`
  - `BRIDGE_RELAY=wss://DOMAIN/agent?role=controller` (ganti DOMAIN dengan domain relay)
  - `BRIDGE_ADDR=127.0.0.1:18741`
- Jalankan di background, lalu cek `GET /health` untuk memastikan `agent_connected` true.
- Bridge kadang mati sendiri — kalau `/health` tidak merespons, jalankan ulang dengan perintah yang sama.

## Batasan yang diketahui

- Hanya monitor utama yang ditangkap.
- Kursor mouse tidak terlihat di frame screenshot.
- Input tidak masuk ke jendela UAC.
- Frame dikirim sebagai base64 di JSON; layar yang aktif berubah memakai sekitar 0,3–0,5 MB/detik.

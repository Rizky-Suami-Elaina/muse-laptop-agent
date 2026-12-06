# Deploy v0.2.0 — langkah demi langkah

JANGAN deploy sebelum membaca bagian peringatan di bawah. Urutan: relay dulu, lalu proxy, lalu bridge, terakhir agent di laptop.

## 0. Yang harus disiapkan

- Token agent RIZKY (isi `token.txt` di sebelah `.exe` v0.1.0 di laptop). Token yang sama dipakai relay dan bridge. **Token tidak boleh tertulis di file apa pun di VPS kecuali `relay.env`, dan tidak boleh masuk GitHub.**
- File dari folder `v0.2.0/` di VM ini:
  - `build/muse-laptop-relay` → VPS `/root/muse-agent-relay/muse-laptop-relay`
  - `relay/muse-laptop-relay.service` → VPS `/etc/systemd/system/muse-laptop-relay.service`
  - `proxy/ws-ssh-proxy.py` → VPS `/root/ws-ssh-proxy.py` (MENGGANTI file lama — baca peringatan dulu)
  - `build/muse-laptop-bridge` → tetap di VM ini
  - `build/muse-laptop-agent-0.2.0.exe` → laptop RIZKY

## 1. Relay di VPS

Di terminal VPS:

```bash
mkdir -p /root/muse-agent-relay
cp muse-laptop-relay /root/muse-agent-relay/muse-laptop-relay
chmod +x /root/muse-agent-relay/muse-laptop-relay
cp muse-laptop-relay.service /etc/systemd/system/muse-laptop-relay.service
```

Buat file `/root/muse-agent-relay/relay.env` (satu baris, tanpa spasi di sekitar `=`):

```
RELAY_TOKEN=<token dari token.txt laptop>
```

Lalu:

```bash
systemctl daemon-reload
systemctl enable muse-laptop-relay
systemctl start muse-laptop-relay
systemctl status muse-laptop-relay --no-pager
journalctl -u muse-laptop-relay -n 20 --no-pager
```

Harus tampil `muse laptop relay v0.2.0 mendengarkan di 127.0.0.1:18081`. Cek juga portnya:

```bash
ss -tlnp | grep 18081
```

## 2. Patch ws-ssh-proxy.py di VPS — BACA DULU

### Peringatan 1: file asli tidak ada salinannya di VM ini

File `proxy/ws-ssh-proxy.py` di sini adalah **rekonstruksi** dari perilaku file live di `/root/ws-ssh-proxy.py` (jalur SSH: cek header `Upgrade: websocket` + `X-Pass: VzGgY1`, teruskan ke 127.0.0.1:22, selain itu 400; tulis pemetaan port ke `/root/ssh-manager/ws-proxy.map`). Sebelum menimpa, **bandingkan dulu** dengan file live:

```bash
cp /root/ws-ssh-proxy.py /root/ws-ssh-proxy.py.bak-20261204
diff /root/ws-ssh-proxy.py /root/ws-ssh-proxy.py
```

Kalau ada baris di file live yang tidak ada di file baru (terutama di sekitar penulisan `ws-proxy.map` dan pengiriman respons 101), **jangan timpa dulu** — salin logika yang hilang itu ke file baru, atau tambahkan rute `/agent` ke file live dengan edit langsung. Yang penting: jalur SSH harus tetap jalan.

### Peringatan 2: format ws-proxy.map

`bw-ssh-mark.sh` membaca `/root/ssh-manager/ws-proxy.map` untuk aturan limit download port 443. File baru menulis entri dengan format:

```
<ip_klien>:<port_klien> <port_lokal_proxy_ke_sshd>
```

Contoh: `127.0.0.1:43020 47894`. Sebelum deploy, lihat isi map yang sekarang:

```bash
cat /root/ssh-manager/ws-proxy.map
```

Kalau formatnya beda dengan contoh di atas, sesuaikan fungsi `record_map` di file baru dengan format yang dipakai `bw-ssh-mark.sh` sekarang. Kalau formatnya salah, limit download 443 bisa bolong.

### Cara pasang

```bash
cp /root/ws-ssh-proxy.py /root/ws-ssh-proxy.py.bak-20261204
cp ws-ssh-proxy.py /root/ws-ssh-proxy.py
python3 -m py_compile /root/ws-ssh-proxy.py
systemctl restart ws-ssh-proxy
systemctl status ws-ssh-proxy --no-pager
journalctl -u ws-ssh-proxy -n 20 --no-pager
```

### Tes SSH tetap jalan (WAJIB sebelum lanjut)

- Dari HP, konek HTTP Injector seperti biasa (akun yang sudah ada). Harus tetap tersambung.
- Kalau gagal: rollback (lihat bagian 6), lalu periksa log `journalctl -u ws-ssh-proxy`.

### Tes rute /agent

Dari VM ini (setelah bridge jalan, lihat bagian 3) atau dengan curl dari VPS:

```bash
curl -s -o /dev/null -w "%{http_code}\n" http://127.0.0.1:18081/agent
```

Harus `401` (tanpa token ditolak — artinya request sampai ke relay). Kalau `000` (connection refused), relay belum jalan. Kalau `400`, cek token/role.

## 3. Bridge di VM Muse

Jalankan di VM ini (latar belakang atau systemd, sesuaikan dengan cara kerja yang sudah ada):

```bash
BRIDGE_TOKEN=<token dari token.txt laptop> \
BRIDGE_RELAY=wss://DOMAIN-KAMU/agent?role=controller \
BRIDGE_ADDR=127.0.0.1:18741 \
./build/muse-laptop-bridge
```

Cek log: harus ada `terhubung ke relay`. Cek health:

```bash
curl -s -H "X-Agent-Token: <token>" http://127.0.0.1:18741/health
```

Sebelum agent laptop konek, `agent_connected` akan `false` — itu normal.

Catatan: bridge dial wss lewat proxy egress VM (HTTP CONNECT ke port 443). Kalau dial gagal, periksa `HTTPS_PROXY` di environment VM.

## 4. Agent v0.2.0 di laptop RIZKY

1. Tutup dulu `muse-laptop-agent.exe` v0.1.0 yang sedang jalan (tutup jendela console-nya).
2. Letakkan `muse-laptop-agent-0.2.0.exe` di folder yang sama (mis. `C:\muse-agent\`) — `token.txt` yang sudah ada akan dipakai lagi, jadi **token tidak berubah**.
3. Klik kanan `.exe` → **Run as administrator**. Biarkan jendela console tetap terbuka.
4. Console harus menampilkan `terhubung ke relay, mulai streaming layar`. Kalau menampilkan `PERINGATAN: program tidak jalan sebagai Administrator`, tutup dan ulangi langkah 3 sebagai admin.
5. Tailscale **tidak perlu lagi** untuk agent ini (tapi boleh tetap terpasang — tidak mengganggu).

## 5. Verifikasi end-to-end

Dari VM ini, setelah semua jalan:

```bash
curl -s -H "X-Agent-Token: <token>" http://127.0.0.1:18741/health
curl -s -o shot.jpg -w "screenshot http=%{http_code}\n" -H "X-Agent-Token: <token>" http://127.0.0.1:18741/screenshot
curl -s -H "X-Agent-Token: <token>" -H "Content-Type: application/json" -X POST -d '{"x":100,"y":100}' http://127.0.0.1:18741/mouse/move
```

- `/health` harus `{"ok":true,"version":"0.2.0","agent_connected":true}`.
- `/screenshot` harus HTTP 200 dan `shot.jpg` berupa JPEG layar laptop.
- `/mouse/move` harus `{"ok":true}` dan kursor di laptop harus pindah.
- Log relay di VPS harus menunjukkan `agent terhubung` dan `controller terhubung`.

## 6. Rollback

Kalau ada yang rusak setelah ganti proxy:

```bash
cp /root/ws-ssh-proxy.py.bak-20261204 /root/ws-ssh-proxy.py
systemctl restart ws-ssh-proxy
systemctl stop muse-laptop-relay
```

Lalu jalankan lagi `.exe` v0.1.0 di laptop seperti semula (lewat Tailscale). v0.1.0 tidak disentuh sama sekali oleh deploy ini.

## 7. Yang belum teruji (harus dites setelah deploy)

- Koneksi wss sungguhan laptop → stunnel 443 → proxy → relay (baru dites lokal lewat proxy tiruan di VM).
- Streaming frame dari layar laptop asli (baru dites dengan frame JPEG palsu dari mock agent).
- Perbaikan ctrl+a dan klik di dialog Excel (baru dites lewat kode — butuh laptop asli).
- Beban CPU/bandwidth streaming di laptop saat layar aktif berubah.

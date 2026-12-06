#!/bin/bash
# Setup relay Muse Laptop Agent di VPS FRESH (sekali jalan).
# Cara pakai (dari folder repo ini, sebagai root):
#   DOMAIN="domain-kamu.com" TOKEN="token-dari-token.txt" bash relay-setup-once.sh
# TOKEN = isi token.txt di sebelah file muse-laptop-agent.exe di laptop.
# DOMAIN = domain yang sudah mengarah (A record) ke IP VPS ini.
#
# Script ini memasang:
# - relay (systemd) di 127.0.0.1:18081
# - nginx + sertifikat TLS (certbot) untuk DOMAIN
# - proxy /agent -> relay
# - proxy / -> ws-ssh-proxy (127.0.0.1:8080) untuk SSH VPN / HTTP Injector.
#   Kalau VPS ini TIDAK menjalankan SSH VPN (ws-ssh-proxy), ganti blok
#   location / menjadi "return 404;" — jangan biarkan location / return 404
#   saat ws-ssh-proxy dipakai, karena itu yang membuat Injector 443 gagal
#   (harus dapat 101 Switching Protocols, bukan 404).
set -e
if [ -z "$DOMAIN" ] || [ -z "$TOKEN" ]; then
  echo "Pakai: DOMAIN=\"domain-kamu.com\" TOKEN=\"token\" bash relay-setup-once.sh"
  exit 1
fi
RELAY_BIN="$(pwd)/build/muse-laptop-relay"
if [ ! -x "$RELAY_BIN" ]; then
  echo "Binary relay tidak ditemukan di $RELAY_BIN"
  echo "Bangun dulu: GOOS=linux go build -trimpath -ldflags=\"-s -w\" -o build/muse-laptop-relay ./relay"
  exit 1
fi
apt-get update -y
apt-get install -y nginx python3-certbot-nginx curl
mkdir -p /root/muse-agent-relay
cp "$RELAY_BIN" /root/muse-agent-relay/muse-laptop-relay
chmod +x /root/muse-agent-relay/muse-laptop-relay
cp relay/muse-laptop-relay.service /etc/systemd/system/muse-laptop-relay.service
printf 'RELAY_TOKEN=%s\n' "$TOKEN" > /root/muse-agent-relay/relay.env
chmod 600 /root/muse-agent-relay/relay.env
systemctl daemon-reload
systemctl enable muse-laptop-relay
systemctl start muse-laptop-relay
cat > /etc/nginx/sites-available/agent <<EOF
server {
    listen 80;
    server_name $DOMAIN;
    location /agent {
        proxy_pass http://127.0.0.1:18081;
        proxy_http_version 1.1;
        proxy_set_header Upgrade \$http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host \$host;
        proxy_read_timeout 86400;
    }
    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Upgrade \$http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host \$host;
        proxy_read_timeout 86400;
    }
}
EOF
ln -sf /etc/nginx/sites-available/agent /etc/nginx/sites-enabled/agent
rm -f /etc/nginx/sites-enabled/default
nginx -t
certbot --nginx -d "$DOMAIN" --non-interactive --agree-tos --register-unsafely-without-email
systemctl restart nginx
systemctl status muse-laptop-relay --no-pager | head -5
ss -tlnp | grep -E '18081|443'
curl -s -o /dev/null -w "agent:%{http_code}\n" http://127.0.0.1:18081/agent
echo SELESAI

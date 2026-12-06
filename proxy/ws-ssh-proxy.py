import socket
import threading

LISTEN_HOST = "127.0.0.1"
LISTEN_PORT = 8080
SSH_HOST = "127.0.0.1"
SSH_PORT = 22
RELAY_HOST = "127.0.0.1"
RELAY_PORT = 18081
XPASS = "VzGgY1"
MAP_FILE = "/root/ssh-manager/ws-proxy.map"


def record_map(client_ip, client_port, local_port):
    try:
        with open(MAP_FILE, "a") as f:
            f.write("%s %s\n" % (client_port, local_port))
    except OSError:
        pass


def splice(src, dst):
    try:
        while True:
            data = src.recv(65536)
            if not data:
                break
            dst.sendall(data)
    except OSError:
        pass
    try:
        dst.shutdown(socket.SHUT_WR)
    except OSError:
        pass


def pipe_pair(a, b):
    t1 = threading.Thread(target=splice, args=(a, b), daemon=True)
    t2 = threading.Thread(target=splice, args=(b, a), daemon=True)
    t1.start()
    t2.start()
    t1.join()
    t2.join()


def read_request(client):
    buf = b""
    while b"\r\n\r\n" not in buf:
        chunk = client.recv(65536)
        if not chunk:
            return None, None
        buf += chunk
        if len(buf) > 65536:
            return None, None
    head, rest = buf.split(b"\r\n\r\n", 1)
    return head, rest


def parse_head(head):
    lines = head.split(b"\r\n")
    request_line = lines[0].decode("iso-8859-1", "replace")
    parts = request_line.split(" ")
    if len(parts) < 2:
        return "", {}
    raw_path = parts[1]
    path = raw_path.split("?", 1)[0]
    headers = {}
    for line in lines[1:]:
        if b":" in line:
            k, v = line.split(b":", 1)
            headers[k.decode("iso-8859-1").strip().lower()] = v.decode("iso-8859-1").strip()
    return path, headers


def handle_client(client, addr):
    client.settimeout(10)
    try:
        head, rest = read_request(client)
        if head is None:
            client.close()
            return
        path, headers = parse_head(head)
        if path == "/agent" or path.startswith("/agent/"):
            try:
                target = socket.create_connection((RELAY_HOST, RELAY_PORT), timeout=10)
            except OSError:
                try:
                    client.sendall(b"HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
                except OSError:
                    pass
                client.close()
                return
            target.sendall(head + b"\r\n\r\n" + rest)
            client.settimeout(None)
            target.settimeout(None)
            pipe_pair(client, target)
            target.close()
            client.close()
            return
        upgrade = headers.get("upgrade", "")
        xpass = headers.get("x-pass", "")
        if "websocket" not in upgrade.lower() or xpass != XPASS:
            try:
                client.sendall(b"HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
            except OSError:
                pass
            client.close()
            return
        try:
            target = socket.create_connection((SSH_HOST, SSH_PORT), timeout=10)
        except OSError:
            client.close()
            return
        record_map(addr[0], addr[1], target.getsockname()[1])
        try:
            client.sendall(b"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
        except OSError:
            target.close()
            client.close()
            return
        if rest:
            try:
                target.sendall(rest)
            except OSError:
                target.close()
                client.close()
                return
        client.settimeout(None)
        target.settimeout(None)
        pipe_pair(client, target)
        target.close()
        client.close()
    except OSError:
        try:
            client.close()
        except OSError:
            pass


def main():
    srv = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    srv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    srv.bind((LISTEN_HOST, LISTEN_PORT))
    srv.listen(128)
    print("ws-ssh-proxy mendengarkan di %s:%d" % (LISTEN_HOST, LISTEN_PORT), flush=True)
    while True:
        client, addr = srv.accept()
        threading.Thread(target=handle_client, args=(client, addr), daemon=True).start()


if __name__ == "__main__":
    main()

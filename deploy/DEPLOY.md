# Deploying Voice Board on a Linux server

This zip has everything the server needs. The web page is built into the
`soundboard` binary.

## Quick path: deploy.sh (what `make deploy` uses)

`make deploy` copies the zip to `bryan@oyd:/home/bryan/soundboard`, unzips it
and runs `deploy.sh`, which restarts the server from that folder.

The first time, `deploy.sh` stops and asks for settings. On the server:

```sh
cd ~/soundboard
cp soundboard.env.example soundboard.env && chmod 600 soundboard.env
nano soundboard.env        # set SOUNDBOARD_PASSWORD
./deploy.sh
```

After that, every `make deploy` just restarts it with the new build.

- Recordings and `board.json` live in `~/soundboard/data` (unzipping a new
  build never touches them).
- Output goes to `~/soundboard/soundboard.log`; the process id is in `soundboard.pid`.
- It listens on `127.0.0.1:8083`, reachable only from the server itself. Put
  HTTPS in front of it (below). The browser only allows microphone recording
  over HTTPS.

## HTTPS in front of the app

Each option forwards requests to `127.0.0.1:8083` and allows uploads up to 50 MB.

### cPanel / WHM (Apache) — Bluehost

1. Point `sound-board.oldyellowdoor.com` at the server (A record).
2. In cPanel → Domains, add `sound-board.oldyellowdoor.com` as a subdomain, so
   Apache has a site for it and AutoSSL issues its certificate. The A record
   alone isn't enough.
3. Add the proxy include, replacing `USER` with the cPanel account name that
   owns the domain:

```sh
sudo mkdir -p /etc/apache2/conf.d/userdata/ssl/2_4/USER/sound-board.oldyellowdoor.com
sudo tee /etc/apache2/conf.d/userdata/ssl/2_4/USER/sound-board.oldyellowdoor.com/soundboard.conf <<'EOF'
ProxyPreserveHost On
ProxyPass        / http://127.0.0.1:8083/
ProxyPassReverse / http://127.0.0.1:8083/
LimitRequestBody 53477376
EOF
sudo /scripts/rebuildhttpdconf && sudo /scripts/restartsrv_httpd
```

Also turn on Force HTTPS Redirect for that domain in cPanel.

### Caddy

```
sound-board.oldyellowdoor.com {
	request_body {
		max_size 51MB
	}
	reverse_proxy 127.0.0.1:8083
}
```

### nginx

```nginx
server {
    listen 443 ssl;
    server_name sound-board.oldyellowdoor.com;
    # ssl_certificate lines from certbot go here

    client_max_body_size 51m;

    location / {
        proxy_pass http://127.0.0.1:8083;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }
}
```

## Alternative: systemd service

Use this or `deploy.sh`, not both: they would fight over the port.

```sh
unzip -o soundboard.zip
sudo useradd --system --home /var/lib/soundboard --shell /usr/sbin/nologin soundboard
sudo install -d -o soundboard -g soundboard -m 750 /var/lib/soundboard
sudo install -D -m 755 soundboard /opt/soundboard/soundboard
sudo install -m 600 soundboard.env.example /etc/soundboard.env
sudo nano /etc/soundboard.env            # set SOUNDBOARD_PASSWORD
sudo install -m 644 soundboard.service /etc/systemd/system/soundboard.service
sudo systemctl daemon-reload
sudo systemctl enable --now soundboard
```

Upgrade: `sudo install -m 755 soundboard /opt/soundboard/soundboard && sudo systemctl restart soundboard`.
Logs: `sudo journalctl -u soundboard -f`.

## Backups

Back up the data folder (`~/soundboard/data`, or `/var/lib/soundboard` with
systemd). It holds every recording.

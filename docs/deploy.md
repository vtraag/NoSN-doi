# Deployment guide

This sets the service up on one rented server with Ubuntu. Visitors connect to
[Caddy](https://caddyserver.com), a web server that handles HTTPS. Caddy passes requests
to the service, which listens only inside the server.

```
visitor ──HTTPS──▶ Caddy :443 ──▶ doi-oa-referral 127.0.0.1:8080 ──▶ table.csv
```

## What you need

- A server with Ubuntu 26.04 LTS, 2 GB of memory or more, and SSH access as `root`
  (see step 2 if your provider gives you the user `ubuntu` instead).
- A domain name, for example `doi.example.org`.
- An [Ubuntu Pro](https://ubuntu.com/pro) token, free for personal use on up to 5 machines.
- On your own computer: this repository, Go 1.24 or later, and `table.csv`
  (see "Use" in the [README](../README.md)).

## First installation

1. **Point the domain at the server.** At your domain provider, add an `A` record with the
   server's IPv4 address and an `AAAA` record with its IPv6 address.

2. **Prepare the server.** If you can only log in as `ubuntu`, first copy your SSH key to
   `root`. This replaces any keys `root` already has:

   ```sh
   ssh ubuntu@SERVER 'sudo install -d -m 700 /root/.ssh && sudo install -m 600 ~/.ssh/authorized_keys /root/.ssh/authorized_keys'
   ```

   Then log in with `ssh root@SERVER` and run:

   ```sh
   apt update && apt full-upgrade -y
   apt install -y caddy curl ufw unattended-upgrades
   dpkg-reconfigure -f noninteractive unattended-upgrades   # automatic security updates
   ufw allow OpenSSH && ufw allow 80/tcp && ufw allow 443 && ufw --force enable
   ```

   Port 80 is needed to obtain the certificate. Restart the server with `reboot` if the
   file `/var/run/reboot-required` exists.

   Caddy is in Ubuntu's community-maintained `universe` section, where some security
   updates come only through Ubuntu Pro. Turn it on with your token:

   ```sh
   pro attach YOUR_TOKEN
   ```

3. **Install the service.** On your own computer:

   ```sh
   deploy/deploy.sh root@SERVER table.csv      # put ARCH=arm64 in front for an ARM server
   ```

4. **Install the web server settings.** Put your domain name in `deploy/Caddyfile`, then:

   ```sh
   ssh root@SERVER mkdir -p /etc/systemd/system/caddy.service.d
   scp deploy/caddy-limits.conf root@SERVER:/etc/systemd/system/caddy.service.d/limits.conf
   scp deploy/Caddyfile root@SERVER:/etc/caddy/Caddyfile
   ssh root@SERVER 'systemctl daemon-reload && systemctl restart caddy'
   ```

5. **Test it.** The first should show an open access address, if the DOI is in your
   table. The second should show doi.org.

   ```sh
   curl -sI https://doi.example.org/10.1038/s41598-019-41695-z | grep -i location
   curl -sI https://doi.example.org/10.1016/j.cell.2020.01.001 | grep -i location
   ```

6. **Set up monitoring.** Have a free uptime monitor check
   `https://doi.example.org/healthz` and email you if it stops answering 204. This matters
   most: with one server, the likeliest failure is the server itself.

## New table or new version

Run `deploy/deploy.sh root@SERVER table.csv` again. It checks the new files first. If the
new version does not start, it puts the previous one back. Visitors notice nothing: Caddy
holds their requests for the second or so that the restart takes.

## If something goes wrong

| | |
|---|---|
| Is it running? | `systemctl status doi-oa-referral caddy` |
| Messages from the service | `journalctl -u doi-oa-referral -n 50` |
| Certificate problems | `journalctl -u caddy -n 50`; check the domain records and port 80 |

Both programs restart by themselves after a crash and when the server restarts.

## Load

Setting up HTTPS connections is by far the heaviest work. Measured on a 4-core virtual
machine that also ran the load generator, so a real server should do better:

| | Requests per second |
|---|---|
| Every request on a new HTTPS connection | 2,400 |
| Requests on open HTTPS connections | 17,000 |
| For comparison, doi.org on average (about 1 billion a month) | 400 |

If that is not enough:

1. Rent a larger server; capacity grows with the number of cores.
2. Put a CDN in front. The answer for a DOI depends on the `Accept` header, so the CDN must
   take that header into account when caching. If it cannot, turn caching off.
3. Add a second server with the same files. The servers share nothing.

## Privacy

Neither program records which DOIs are looked up. Caddy logs only errors.

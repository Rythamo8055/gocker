---
title: Old Android phones (ARM64)
short: Old Android phones
description: What we saw running Gocker v0.7.21 on a Samsung Galaxy A71 (stock Android 13, linux/arm64).
---
This page records what actually happened when running the official `v0.7.21` `linux/arm64` binary on a repaired **Samsung Galaxy A71 (`SM-A715F`)**. Nothing here is assumed or extrapolated beyond those measurements.

## Test setup

- **Device:** Samsung Galaxy A71 (`SM-A715F`, `arm64-v8a`)
- **System:** stock Android 13 (SDK 33), kernel `4.14.190-27200287-abA715FXXSBDXB1`
- **Memory & storage:** `7,519 MB` (~8 GB) RAM, `110 GB` `/data` (`104 GB` free)
- **Installed tools:** no Docker, no `systemd`, no OpenRC, no `cloudflared`
- **Binary:** official `gocker-linux-arm64` (`v0.7.21`, `49 MB`, statically linked), run directly at `/data/local/tmp/gocker` via `adb shell`

## What worked

- `gocker version` prints `gocker v0.7.21 linux/arm64` — the binary runs natively on stock Android 13 without Termux or `proot`.
- `gocker serve` starts cleanly with no Docker, `systemd`, or OpenRC:
  - Panel listens on `http://127.0.0.1:7878` and answers `HTTP 200`.
  - Reverse proxy listens on `http://127.0.0.1:8080` and answers `HTTP 404` for an unknown host.
  - Data directory is created cleanly with SQLite + WAL (`1.1 MB` total, including `gocker.db`, `gocker.db-wal`, `docker.json`, `secret.key`, `setup-token`, and `process/`).
  - `gocker setup-token` prints a valid setup address.
  - `gocker guide` prints the guide cleanly.
  - Security checks work: `403 bad_origin` on a mismatched origin and `401 unauthorized` on `/api/v1/{system,apps,servers,security,engine}`.

## Measured memory, latency and temperature

- **Latency (20 requests to `http://127.0.0.1:7878/`):** `20/20` `HTTP 200`, min `2 ms`, avg `4 ms`, max `13 ms`.
- **Proxy unknown host (`http://127.0.0.1:8080/`):** `HTTP 404` in `5.7 ms`.
- **Memory:**
  - Idle (`t=5s`): `VmRSS 42,860 kB` (`41.9 MB`), `Pss 88,800 kB`, `12` threads.
  - After 15-request burst: `VmRSS 42,860 kB`, `Pss 88,824 kB`, `12` threads.
  - Idle (`t+10s`): `VmRSS 42,860 kB`, `Pss 89,096 kB`, `12` threads.
  - After 20-request latency test: `VmRSS 43,384 kB` (`42.4 MB`), `Pss 90,712 kB`, `13` threads.
- **Battery temperature while charging:** `30.5 °C` to `31.3 °C`.

## What did not work (or was missing)

- **No warning about missing Docker / init system:** startup logs only show:
  ```text
  level=INFO msg="Gocker is running" version=v0.7.21 panel=http://127.0.0.1:7878 data=/data/local/tmp/gocker-test-data
  level=INFO msg="nobody has an account yet; this command shows the address for the first one: gocker setup-token"
  level=INFO msg="the proxy listens" addr=127.0.0.1:8080
  ```
- **Standard Linux paths missing on stock Android 13:**
  - `/etc/resolv.conf` (missing)
  - `/etc/ssl/certs` (missing; Android keeps CA certificates under `/system/etc/security/cacerts`)
  - `/tmp` (missing; tools that assume `/tmp` fail)
  - `/usr/bin/env` (missing)
  - `/var/run/docker.sock` (missing)
- **Present:** `/bin/sh` and `/system/bin/sh`.

## Not tested yet

- Real Linux on the A71 (such as postmarketOS) with Docker.
- Cloudflare Tunnel on home Wi-Fi without port forwarding.
- Automatic start after reboot and multi-day memory/thermal behavior.

## Tips for phones left plugged in

- Keep the phone cool and ventilated; old batteries can swell under constant charge and heat.
- If your phone supports it, cap charging around 60–80% instead of sitting at 100% all day.
- Treat a recycled phone as a low-power home lab or test box behind a tunnel, not as production hosting for client sites.

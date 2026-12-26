---
name: msu2-core
description: Drive, diagnose, and push status or images to an MSU2_MINI (160x80) USB screen using msu2driver CLI without HTTP daemons.
---

# msu2driver Core Workflow

`msu2driver` controls MSU2_MINI (`1a86:fe0c`, CH32x035) USB displays over CDC-ACM serial using a single pure-Go binary with an embedded 10px pan-CJK bitmap font (`zh`/`ja`/`en`/symbols).

## 1. Diagnose device & permissions

```bash
msu2driver doctor
msu2driver doctor --json
```

If Linux reports permission denied on `/dev/ttyACM*`, add the user to `dialout` (and re-login) or add a udev rule matching `idVendor=="1a86"`, `idProduct=="fe0c"`.

## 2. Daemonless status pushing (preferred for agents/scripts)

`msu2driver` requires **no HTTP server**. Use the atomic file-based slot mailbox:

```bash
# Push custom status using the built-in kv-card template with a 60s TTL
msu2driver push --slot canvas --ttl 60s --priority 20 \
  --template kv-card \
  --data '{"Title":"canvas","Badge":"3/3 ✓","Line1":"Build passing","Line2":"Jobs: 0 pending","Line3":"Latency: 14ms","Progress":82}'

# Update slot state only (picked up by `msu2driver run`)
msu2driver state set canvas --ttl 60s --template kv-card --data '{"Title":"canvas","Badge":"OK","Line1":"Ready"}'
msu2driver state list --json
msu2driver state clear canvas
```

If no `msu2driver run` process holds the device lock, `push --slot` renders and writes directly to the hardware over the advisory file lock.

## 3. External renderer pipeline (Live2D / Spine / HTML5 / Canvas)

Render any custom visual externally to PNG/GIF at `160x80` (landscape) or `80x160` (portrait with `--rotate 90`):

```bash
msu2driver push --image frame.png
msu2driver push --image portrait.png --rotate 90
msu2driver push --gif pet.gif --loop
```

## 4. Low-level debugging

All low-level commands live under `msu2driver debug`:

```bash
msu2driver debug devices --json
msu2driver debug probe --json
msu2driver debug fill 00ffff
msu2driver debug adc 9
msu2driver debug hw-rotate 1
```

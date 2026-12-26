# msu2driver

Cross-platform, `CGO_ENABLED=0` CLI driver for **MSU2_MINI** (`1a86:fe0c`, CH32x035, 160×80 RGB565) USB displays speaking the factory MSN 6-byte serial protocol.

## Highlights

- **Single static binary** (`linux/amd64`, `linux/arm64`, `windows/amd64`, optional `darwin/arm64`), no hardcoded ports, paths, or system fonts.
- **Embedded 10px pan-CJK pixel font** (`Fusion Pixel 10px zh_hans`, OFL-1.1, packed into 208 KB gzipped M2BF bitmap table covering Chinese, Japanese, English, and UI symbols).
- **Declarative YAML templates** with Ink-inspired `row`/`column`/`stack` flex primitives, `text`, `bar`, `sparkline`, inline `bitmap` pixel icons, threshold color rules, and `0|90|180|270` rotation.
- **Daemonless slot mailbox** (atomic JSON/image files + cross-platform advisory lock — **no HTTP server** required for agent or script integration).
- **External renderer pipeline** (`push --image` / `push --gif`) for Live2D, Spine, HTML5, or custom Canvas dashboards.
- **Bundled AI agent skills** via `msu2driver skills` (`go:embed skills`).

## Quick Start

```bash
# Check USB detection, permissions, embedded font, and handshake
msu2driver doctor

# Run live host monitor
msu2driver run -t sys-bars
msu2driver run -t sys-portrait

# Offline preview (no hardware needed)
msu2driver render -t sys-grid -o preview.png
msu2driver render -t sys-portrait -o portrait.png

# Daemonless push (works with or without `msu2driver run`)
msu2driver push --slot canvas --ttl 60s -t kv-card \
  --data '{"Title":"canvas","Badge":"OK ✓","Line1":"Build green","Progress":100}'

# External image / GIF animation
msu2driver push --image arona.png
msu2driver push --gif pet.gif --loop

# Low-level debugging
msu2driver debug probe --json
msu2driver debug fill 00ffff
msu2driver debug adc 9
msu2driver debug hw-rotate 1

# Agent instructions
msu2driver skills
msu2driver skills read core
```

## Install

Linux / macOS:
```bash
curl -fsSL https://raw.githubusercontent.com/thezzisu/msu2driver/main/scripts/install.sh | bash
```

Windows (PowerShell):
```powershell
irm https://raw.githubusercontent.com/thezzisu/msu2driver/main/scripts/install.ps1 | iex
```

Self-update:
```bash
msu2driver update
```

## Linux Permissions

Either add your user to `dialout` (re-login to take effect):
```bash
sudo usermod -aG dialout "$USER"
```
Or install a udev rule for `1a86:fe0c`:
```bash
sudo tee /etc/udev/rules.d/99-msu2-mini.rules <<'EOF'
SUBSYSTEM=="tty", ATTRS{idVendor}=="1a86", ATTRS{idProduct}=="fe0c", MODE="0666", TAG+="uaccess"
EOF
sudo udevadm control --reload-rules && sudo udevadm trigger --subsystem-match=tty
```

## Third-Party Notices

See `THIRD_PARTY_NOTICES` and `assets/licenses/fusion-pixel/`.

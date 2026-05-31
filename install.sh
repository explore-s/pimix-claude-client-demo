#!/usr/bin/env bash
# pimix-claude-client installer (Linux + macOS).
#
# Usage:
#   curl -fsSL https://dl.pimix.ai/install.sh | bash
#   curl -fsSL https://dl.pimix.ai/install.sh | bash -s -- --version v0.1.0
#   curl -fsSL https://dl.pimix.ai/install.sh | bash -s -- --uninstall
#
# Env:
#   PIMIX_VERSION       — version to install (default: latest)
#   PIMIX_INSTALL_DIR   — install dir       (default: ~/.local/bin)
#   PIMIX_DL_BASE       — download base URL (default: https://dl.pimix.ai)
#   NO_COLOR            — disable ANSI output
#
# Flags:
#   --version <v>          Install a specific version
#   --install-dir <path>   Override install dir
#   --dl-base <url>        Override download base URL
#   --uninstall            Run `pimix uninstall -y` if pimix is on PATH
#   --force                Reinstall even if pimix already exists
#   --no-install-claude    Skip auto-install of Claude Code official CLI
#   -h | --help            Show help and exit

set -euo pipefail

# ---------- defaults / flag parsing ----------

PIMIX_VERSION="${PIMIX_VERSION:-latest}"
INSTALL_DIR="${PIMIX_INSTALL_DIR:-${HOME}/.local/bin}"
DL_BASE="${PIMIX_DL_BASE:-https://github.com/explore-s/pimix-claude-client-demo/releases/download}"
FORCE=0
DO_UNINSTALL=0
INSTALL_CLAUDE=1

usage() {
  sed -n '2,30p' "$0" | sed 's/^# \?//'
  exit 0
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -h|--help) usage ;;
    --version) PIMIX_VERSION="$2"; shift 2 ;;
    --install-dir) INSTALL_DIR="$2"; shift 2 ;;
    --dl-base) DL_BASE="$2"; shift 2 ;;
    --force) FORCE=1; shift ;;
    --uninstall) DO_UNINSTALL=1; shift ;;
    --no-install-claude) INSTALL_CLAUDE=0; shift ;;
    *) echo "Unknown flag: $1" >&2; exit 2 ;;
  esac
done

# ---------- output helpers ----------

if [[ -t 1 && -z "${NO_COLOR:-}" ]]; then
  C_RESET=$'\e[0m'; C_DIM=$'\e[2m'; C_OK=$'\e[32m'; C_WARN=$'\e[33m'; C_ERR=$'\e[31m'
else
  C_RESET=; C_DIM=; C_OK=; C_WARN=; C_ERR=
fi
step() { printf "%s→%s %s\n" "$C_DIM" "$C_RESET" "$*"; }
ok()   { printf "  %s✓%s %s\n" "$C_OK" "$C_RESET" "$*"; }
warn() { printf "%s⚠%s %s\n" "$C_WARN" "$C_RESET" "$*" >&2; }
die()  { printf "%s✗%s %s\n" "$C_ERR" "$C_RESET" "$*" >&2; exit 1; }

# ---------- uninstall path ----------

if [[ "$DO_UNINSTALL" -eq 1 ]]; then
  if command -v pimix >/dev/null 2>&1; then
    step "running 'pimix uninstall -y'"
    exec pimix uninstall -y
  fi
  warn "pimix not found on PATH; nothing to do"
  exit 0
fi

# ---------- platform detection ----------

detect_os() {
  case "$(uname -s)" in
    Linux*)  echo linux ;;
    Darwin*) echo darwin ;;
    *) die "unsupported OS: $(uname -s) — Windows users: use install.ps1" ;;
  esac
}

detect_arch() {
  local raw
  raw="$(uname -m)"
  case "$raw" in
    x86_64|amd64) echo amd64 ;;
    aarch64|arm64) echo arm64 ;;
    *) die "unsupported arch: $raw" ;;
  esac
}

OS="$(detect_os)"
ARCH="$(detect_arch)"

# Rosetta 2 check on Apple Silicon
if [[ "$OS" == "darwin" && "$ARCH" == "amd64" ]]; then
  if sysctl -n sysctl.proc_translated 2>/dev/null | grep -q '^1$'; then
    warn "running under Rosetta 2; installing arm64 build for native performance"
    ARCH=arm64
  fi
fi

BIN_NAME="pimix-${OS}-${ARCH}"

# ---------- existing-install check ----------

if [[ -x "${INSTALL_DIR}/pimix" && "$FORCE" -eq 0 ]]; then
  current_ver="$("${INSTALL_DIR}/pimix" --version 2>/dev/null | head -1 || echo unknown)"
  warn "pimix already installed: ${current_ver}"
  warn "use --force to reinstall, or 'pimix update' once it's implemented"
  exit 0
fi

# ---------- download + verify ----------

if [[ "$PIMIX_VERSION" == "latest" && "$DL_BASE" == *"/releases/download" ]]; then
  # GitHub Releases "latest" alias requires a different URL pattern:
  #   releases/download/latest/X    ← what naive substitution gives → 404
  #   releases/latest/download/X    ← what GitHub actually accepts
  URL="${DL_BASE%/download}/latest/download/${BIN_NAME}"
else
  URL="${DL_BASE%/}/${PIMIX_VERSION}/${BIN_NAME}"
fi
SHA_URL="${URL}.sha256"

step "create install dir: ${INSTALL_DIR}"
mkdir -p "${INSTALL_DIR}"
ok "ready"

TMPDIR="$(mktemp -d)"
trap 'rm -rf "${TMPDIR}"' EXIT

step "download ${BIN_NAME} (${PIMIX_VERSION})"
if command -v curl >/dev/null 2>&1; then
  curl -fsSL "${URL}" -o "${TMPDIR}/${BIN_NAME}" || die "download failed: ${URL}"
elif command -v wget >/dev/null 2>&1; then
  wget -qO "${TMPDIR}/${BIN_NAME}" "${URL}" || die "download failed: ${URL}"
else
  die "neither curl nor wget available"
fi
ok "downloaded ($(wc -c < "${TMPDIR}/${BIN_NAME}") bytes)"

step "verify SHA256"
if curl -fsSL "${SHA_URL}" -o "${TMPDIR}/${BIN_NAME}.sha256" 2>/dev/null \
   || wget -qO "${TMPDIR}/${BIN_NAME}.sha256" "${SHA_URL}" 2>/dev/null; then
  expected="$(awk '{print $1}' "${TMPDIR}/${BIN_NAME}.sha256")"
  if command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "${TMPDIR}/${BIN_NAME}" | awk '{print $1}')"
  else
    actual="$(sha256sum "${TMPDIR}/${BIN_NAME}" | awk '{print $1}')"
  fi
  if [[ "$expected" != "$actual" ]]; then
    rm -f "${TMPDIR}/${BIN_NAME}"
    die "SHA256 mismatch! expected=${expected} actual=${actual}"
  fi
  ok "SHA256 verified"
else
  warn "no .sha256 manifest at ${SHA_URL}; skipping verification"
fi

# ---------- install ----------

step "install → ${INSTALL_DIR}/pimix"
mv "${TMPDIR}/${BIN_NAME}" "${INSTALL_DIR}/pimix"
chmod +x "${INSTALL_DIR}/pimix"

# macOS: strip the quarantine attribute Gatekeeper applies to downloaded files.
if [[ "$OS" == "darwin" ]]; then
  xattr -dr com.apple.quarantine "${INSTALL_DIR}/pimix" 2>/dev/null || true
fi
ok "installed"

# ---------- run pimix setup -y ----------

step "run 'pimix setup -y'"
"${INSTALL_DIR}/pimix" setup -y || die "pimix setup failed"

# ---------- official Claude Code CLI ----------

if [[ "$INSTALL_CLAUDE" -eq 1 ]]; then
  if command -v claude >/dev/null 2>&1; then
    ok "Claude Code already on PATH: $(command -v claude)"
  else
    warn "Claude Code official CLI not detected."
    warn "Anthropic 官方安装脚本在中国大陆地区被拦截,请用 npm 镜像装(国内可达):"
    warn ""
    warn "  Node.js (Ubuntu/Debian):"
    warn "    curl -fsSL https://deb.nodesource.com/setup_20.x | sudo -E bash -"
    warn "    sudo apt-get install -y nodejs"
    warn ""
    warn "  Claude Code CLI:"
    warn "    sudo npm install -g @anthropic-ai/claude-code --registry=https://registry.npmmirror.com"
    warn ""
    warn "装完后回来跑 'pimix run -- -p hello' 验证。"
  fi
else
  warn "skipping Claude Code auto-install (--no-install-claude)"
fi

# ---------- done ----------

echo
ok "pimix $(${INSTALL_DIR}/pimix --version 2>&1 | head -1) installed"
echo "  ${C_DIM}run 'exec \$SHELL' or open a new terminal, then 'pimix --help'${C_RESET}"

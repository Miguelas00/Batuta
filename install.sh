#!/usr/bin/env sh
# Instala Batuta desde la última release de GitHub (Linux/macOS). Si aún no hay
# ninguna release y tienes Go, lo compila con `go install` desde main.
# Uso: curl -fsSL https://raw.githubusercontent.com/Miguelas00/FusionIA/main/install.sh | sh
# Variables: BATUTA_VERSION=v0.3.0  BATUTA_BIN_DIR=~/.local/bin
set -eu
repo="Miguelas00/FusionIA"
dir="${BATUTA_BIN_DIR:-$HOME/.local/bin}"
os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in linux|darwin) ;; *) echo "Sistema no soportado: $os" >&2; exit 1;; esac
case "$(uname -m)" in x86_64|amd64) arch=amd64;; aarch64|arm64) arch=arm64;;
  *) echo "Arquitectura no soportada: $(uname -m)" >&2; exit 1;; esac
ver="${BATUTA_VERSION:-}"
if [ -z "$ver" ]; then
  api="https://api.github.com/repos/$repo/releases/latest"
  code=$(curl -sSL -o /dev/null -w '%{http_code}' "$api" 2>/dev/null || true)
  case "$code" in
    200) ver=$(curl -fsSL "$api" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n1 || true)
         [ -n "$ver" ] || { echo "No pude leer la última versión de GitHub." >&2; exit 1; } ;;
    404) ver="" ;;  # aún no hay ninguna release
    *) echo "No pude consultar GitHub (HTTP ${code:-sin respuesta}). Prueba más tarde o usa BATUTA_VERSION=vX.Y.Z." >&2; exit 1 ;;
  esac
fi
if [ -z "$ver" ]; then
  if command -v go >/dev/null 2>&1; then
    echo "No hay ninguna release todavía: compilando desde main con go install…"
    mkdir -p "$dir"
    GOBIN="$dir" GOTOOLCHAIN=auto go install "github.com/$repo/cmd/batuta@main"
    echo "✓ Instalado en $dir/batuta"
    case ":$PATH:" in *":$dir:"*) ;; *) echo "Añade $dir a tu PATH." ;; esac
    echo "Necesitas 'claude' y/o 'agy' instalados y con sesión iniciada."
    exit 0
  fi
  echo "No hay ninguna release publicada todavía y no tienes Go para compilarlo (https://go.dev/dl)." >&2
  exit 1
fi
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
file="batuta_${ver#v}_${os}_${arch}.tar.gz"
base="https://github.com/$repo/releases/download/$ver"
echo "Descargando Batuta $ver ($os/$arch)…"
curl -fsSL "$base/$file" -o "$tmp/$file"
curl -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt"
( cd "$tmp" && awk -v f="$file" '$2 == f' checksums.txt | grep -q . \
    && awk -v f="$file" '$2 == f' checksums.txt | { sha256sum -c - 2>/dev/null || shasum -a 256 -c -; } >/dev/null ) \
  || { echo "La suma de comprobación no coincide. Abortando." >&2; exit 1; }
tar -xzf "$tmp/$file" -C "$tmp" batuta
mkdir -p "$dir"; install -m 755 "$tmp/batuta" "$dir/batuta"
echo "✓ Instalado en $dir/batuta"
case ":$PATH:" in *":$dir:"*) ;; *) echo "Añade $dir a tu PATH." ;; esac
echo "Necesitas 'claude' y/o 'agy' instalados y con sesión iniciada."

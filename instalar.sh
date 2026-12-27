#!/usr/bin/env bash
# Instalador rápido: descarga el proyecto y ejecuta install.sh. Volver a ejecutarlo actualiza sin perder datos.
set -euo pipefail

principal() {
  local repo=mtandazo35/syslog-installer rama=${RAMA:-main} destino=/root/syslog-installer tmp
  [ "$(id -u)" -eq 0 ] || { echo "Ejecutar como root" >&2; exit 1; }
  # shellcheck disable=SC1091
  . /etc/os-release
  if [ "${ID:-} ${VERSION_ID:-}" != "debian 13" ] && ! docker compose version >/dev/null 2>&1; then
    echo "Probado en Debian 13. En otro sistema instalar antes Docker con 'docker compose'." >&2
    exit 1
  fi
  if ! command -v curl >/dev/null; then
    apt-get update -qq && apt-get install -y -qq curl ca-certificates
  fi
  tmp=$(mktemp -d)
  trap "rm -rf '$tmp'" EXIT
  curl -fsSL "https://github.com/$repo/archive/refs/heads/$rama.tar.gz" -o "$tmp/p.tar.gz"
  install -d -m 700 "$destino"
  tar -xzf "$tmp/p.tar.gz" -C "$destino" --strip-components=1
  chmod +x "$destino"/*.sh
  "$destino/install.sh"
}

principal "$@"

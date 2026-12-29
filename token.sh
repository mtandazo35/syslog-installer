#!/usr/bin/env bash
# Tokens de API de la central. Se ejecuta en el servidor de la central; la clave maestra no sale de él.
#   token.sh crear NOMBRE [DIAS]   # muestra el token una sola vez
#   token.sh lista
#   token.sh revocar ID
set -euo pipefail
. /opt/syslog/ajustes.env
[ "$(id -u)" -eq 0 ] || { echo "Ejecutar como root" >&2; exit 1; }
[ -n "${CENTRAL:-}" ] || { echo "Este servidor no es la central" >&2; exit 1; }
base="http://${CENTRAL_DIRECCION:-$(hostname -I | awk '{print $1}')}:${PUERTO_CENTRAL:-9440}"

pedir() { # método ruta [cuerpo]; la clave va por la entrada de curl para que no se vea en la lista de procesos
  printf 'header = "Authorization: Bearer %s"\n' "$(cat /opt/syslog/secretos/clave_central)" |
    curl -sS --max-time 10 -K - -X "$1" ${3:+-d "$3"} -w '\n%{http_code}\n' "$base$2"
}

case "${1:-}" in
  crear)
    [[ "${2:-}" =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$ ]] || { echo "Nombre: letras, números, punto, - o _" >&2; exit 2; }
    [[ "${3:-0}" =~ ^[0-9]{1,4}$ ]] || { echo "Días no válidos" >&2; exit 2; }
    pedir POST /tokens "{\"nombre\":\"$2\",\"dias\":${3:-0}}" ;;
  lista) pedir GET /tokens ;;
  revocar)
    [[ "${2:-}" =~ ^t[0-9a-f]+$ ]] || { echo "Falta el id (ver: token.sh lista)" >&2; exit 2; }
    pedir DELETE "/tokens/$2" ;;
  *) sed -n '2,5p' "$0" >&2; exit 2 ;;
esac

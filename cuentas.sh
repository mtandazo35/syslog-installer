#!/usr/bin/env bash
# Cuentas de consulta: cada una (cN) solo lee el inquilino N. El acceso lo aplica vmauth.
#   cuentas.sh alta N     # la clave se lee de la entrada estándar; sin ella se genera y se muestra
#   cuentas.sh baja N
#   cuentas.sh lista
#   cuentas.sh generar    # reescribe secretos/auth.yml (lo usa install.sh)
set -euo pipefail

DIR=${SYSLOG_DIR:-/opt/syslog}   # SYSLOG_DIR solo lo cambian las pruebas
# shellcheck disable=SC1091
. "$DIR/ajustes.env"
PUERTO_INTERNO=${PUERTO_INTERNO:-9429}
CUENTAS="$DIR/secretos/cuentas"

[ "$(id -u)" -eq 0 ] || { echo "Ejecutar como root" >&2; exit 1; }
install -d -m 700 "$CUENTAS"
# Un cambio a la vez (la API de altas y la consola pueden coincidir).
exec 9>>"$DIR/secretos/.candado"
flock 9

numero() { # valida y devuelve el número de cuenta
  [[ "${1:-}" =~ ^[1-9][0-9]{0,3}$ ]] && [ "$1" -le "$EMPRESAS" ] ||
    { echo "Número de cuenta no válido (1 a $EMPRESAS)" >&2; exit 2; }
  echo "$1"
}

generar() {
  local tmp basica f n
  basica=$(printf '%s:%s' "$USUARIO" "$(cat "$DIR/secretos/clave_web")" | base64 -w0)
  tmp=$(umask 077; mktemp "$DIR/secretos/.auth.XXXXXX")
  {
    cat <<YML
# Generado por cuentas.sh: no editar.
users:
  - username: "$USUARIO"
    password: "$(cat "$DIR/secretos/clave_web")"
    url_prefix: "http://127.0.0.1:$PUERTO_INTERNO"
YML
    for f in "$CUENTAS"/*; do
      [ -f "$f" ] || continue
      n=${f##*/}
      cat <<YML
  - username: "c$n"
    password: "$(cat "$f")"
    url_map:
      - src_paths:
          - "/select/logsql/(query|tail|hits|stats_query|stats_query_range|field_names|field_values|streams)"
        url_prefix: "http://127.0.0.1:$PUERTO_INTERNO"
        headers:
          - "Authorization: Basic $basica"
          - "AccountID: $n"
          - "ProjectID: 0"
YML
    done
  } > "$tmp"
  mv "$tmp" "$DIR/secretos/auth.yml"
}

case "${1:-}" in
  alta)
    n=$(numero "${2:-}")
    clave=""
    [ -t 0 ] || IFS= read -r clave || true
    generada=0
    if [ -z "$clave" ]; then
      clave=$(head -c 24 /dev/urandom | base64 | tr -d '/+=\n'); generada=1
    fi
    [[ "$clave" =~ ^[A-Za-z0-9_-]{16,128}$ ]] || { echo "Clave no válida: 16 a 128 letras, números, - o _" >&2; exit 2; }
    (umask 077; printf '%s' "$clave" > "$CUENTAS/$n")
    generar
    echo "Cuenta c$n activa (puerto $((PUERTO_EMPRESA_INICIAL + n - 1)))"
    [ "$generada" -eq 0 ] || echo "Clave: $clave"
    ;;
  baja)
    n=$(numero "${2:-}")
    rm -f -- "${CUENTAS:?}/${n:?}"
    generar
    echo "Cuenta c$n sin acceso (sus registros caducan con la retención)"
    ;;
  lista)
    for f in "$CUENTAS"/*; do if [ -f "$f" ]; then echo "c${f##*/}"; fi; done | sort -V
    ;;
  generar) generar ;;
  *) sed -n '2,7p' "$0" >&2; exit 2 ;;
esac

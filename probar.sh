#!/usr/bin/env bash
# Envía mensajes de prueba y comprueba que cada puerto los guarda en su inquilino. Deja mensajes "prueba-*".
set -euo pipefail
. /opt/syslog/ajustes.env
clave=$(cat /opt/syslog/secretos/clave_web)
base="http://127.0.0.1:$PUERTO_WEB"
marca="prueba-$(date +%s)"
ip=$(ip -4 route get 192.0.2.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p')
[ -n "$ip" ] || ip=$(hostname -I | awk '{print $1}')
fallos=0
ultimo=$((PUERTO_EMPRESA_INICIAL + EMPRESAS - 1))

enviar() { # protocolo puerto
  printf '<134>Dec 31 23:59:59 equipo-prueba app: %s-%s-%s\n' "$marca" "$1" "$2" > "/dev/$1/$ip/$2"
}
buscar() { # inquilino texto
  curl -sf -u "$USUARIO:$clave" -H "AccountID: $1" -H 'ProjectID: 0' \
    "$base/select/logsql/query" --data-urlencode "query=\"$2\""
}
ok() { echo "  OK    $1"; }
mal() { echo "  FALLO $1"; fallos=$((fallos + 1)); }

casos="514:0 $PUERTO_EMPRESA_INICIAL:1 $ultimo:$EMPRESAS"
for c in $casos; do for p in udp tcp; do enviar $p "${c%:*}"; done; done
sleep 4
for c in $casos; do
  puerto=${c%:*}; t=${c#*:}
  for p in udp tcp; do
    r=$(buscar "$t" "$marca-$p-$puerto")
    if grep -q "\"remote_ip\":\"$ip" <<<"$r"; then ok "$p $puerto -> inquilino $t con IP de origen"; else mal "$p $puerto -> inquilino $t: $r"; fi
  done
done
r=$(buscar 2 "$marca"); [ -z "$r" ] && ok "otro inquilino no ve nada" || mal "inquilino 2 ve: $r"
for ruta in /select/logsql/query /select/vmui/; do
  c=$(curl -s -o /dev/null -w '%{http_code}' "$base$ruta?query=*")
  [ "$c" = 401 ] && ok "$ruta sin clave -> 401" || mal "$ruta sin clave -> $c"
done
c=$(curl -s -o /dev/null -w '%{http_code}' -u "$USUARIO:$clave" "$base/delete/run_task?filter=*")
[ "$c" != 200 ] && ok "borrado desactivado ($c)" || mal "el borrado responde 200"
# Cuentas: dos de prueba en números libres (los más altos), cada una solo ve lo suyo.
cd "$(dirname "${BASH_SOURCE[0]}")"
libres=()
for ((n = EMPRESAS; n >= 1 && ${#libres[@]} < 2; n--)); do
  [ -e "/opt/syslog/secretos/cuentas/$n" ] || libres+=("$n")
done
a=${libres[0]}; b=${libres[1]}
ka="prueba_a_$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')"
kb="prueba_b_$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')"
trap './cuentas.sh baja "$a" >/dev/null; ./cuentas.sh baja "$b" >/dev/null' EXIT
./cuentas.sh alta "$a" <<<"$ka" >/dev/null
./cuentas.sh alta "$b" <<<"$kb" >/dev/null
enviar udp $((PUERTO_EMPRESA_INICIAL + a - 1)); enviar udp $((PUERTO_EMPRESA_INICIAL + b - 1))
sleep 7
como() { curl -s -u "c$1:$2" "${@:3}" "$base/select/logsql/query" --data-urlencode "query=\"$marca\""; }
codigo() { curl -s -o /dev/null -w '%{http_code}' "$@"; }
r=$(como "$a" "$ka")
if grep -q "$marca-udp-$((PUERTO_EMPRESA_INICIAL + a - 1))" <<<"$r" && ! grep -q "$marca-udp-$((PUERTO_EMPRESA_INICIAL + b - 1))" <<<"$r"
then ok "c$a ve lo suyo y no lo de c$b"; else mal "c$a: $r"; fi
r=$(como "$a" "$ka" -H "AccountID: $b" -H 'ProjectID: 0')
if grep -q "$marca-udp-$((PUERTO_EMPRESA_INICIAL + b - 1))" <<<"$r"; then mal "c$a cambia de cuenta con la cabecera"; else ok "la cabecera AccountID del cliente no vale"; fi
c=$(codigo -u "c$a:$kb" "$base/select/logsql/query?query=*")
[ "$c" = 401 ] && ok "clave de otra cuenta -> 401" || mal "clave ajena -> $c"
for ruta in /select/tenant_ids /insert/jsonline /delete/run_task /select/vmui/ /metrics /flags; do
  c=$(codigo -u "c$a:$ka" "$base$ruta")
  [ "$c" != 200 ] && ok "c$a no entra a $ruta ($c)" || mal "c$a entra a $ruta"
done
c=$(codigo "http://$ip:${PUERTO_INTERNO:-9429}/select/logsql/query?query=*" || true)
[ "$c" = 000 ] && ok "VictoriaLogs no responde desde fuera" || mal "puerto interno abierto en $ip ($c)"
./cuentas.sh baja "$a" >/dev/null; sleep 7
c=$(codigo -u "c$a:$ka" "$base/select/logsql/query?query=*")
[ "$c" = 401 ] && ok "cuenta dada de baja -> 401" || mal "baja -> $c"
if [ -n "${ALTAS_PERMITIDAS:-}" ]; then
  if docker exec syslog-altas python -m unittest -q test_altas >/dev/null 2>&1; then ok "pruebas de la API de altas"; else mal "pruebas de la API de altas"; fi
  c=$(codigo -H "Authorization: Bearer $(cat /opt/syslog/secretos/clave_altas)" "http://127.0.0.1:${PUERTO_ALTAS:-9430}/cuentas")
  [ "$c" = 403 ] && ok "altas: origen no permitido -> 403" || mal "altas desde esta máquina -> $c"
fi
if [ -n "${CENTRAL:-}" ]; then
  base_c="http://127.0.0.1:${PUERTO_CENTRAL:-9440}"
  c=$(codigo "$base_c/salud")
  [ "$c" = 200 ] && ok "central responde" || mal "central -> $c"
  c=$(codigo -u x:y "$base_c/select/logsql/query?query=*")
  [ "$c" = 401 ] && ok "central: consulta sin llave válida -> 401" || mal "central consulta -> $c"
  c=$(codigo "$base_c/tokens")
  [ "$c" = 401 ] || [ "$c" = 403 ] && ok "central: claves cerradas ($c)" || mal "central /tokens -> $c"
  c=$(codigo "$base_c/servicios")
  [ "$c" = 401 ] || [ "$c" = 403 ] && ok "central: administración cerrada ($c)" || mal "central /servicios -> $c"
fi
echo "Fallos: $fallos"
[ "$fallos" -eq 0 ]

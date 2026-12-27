#!/usr/bin/env bash
# Envía mensajes de prueba y comprueba que cada puerto los guarda en su inquilino. Deja mensajes "prueba-*".
set -euo pipefail
. /opt/syslog/ajustes.env
clave=$(cat /opt/syslog/secretos/clave_web)
base="http://127.0.0.1:$PUERTO_WEB"
marca="prueba-$(date +%s)"
ip=$(hostname -I | awk '{print $1}')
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
echo "Fallos: $fallos"
[ "$fallos" -eq 0 ]

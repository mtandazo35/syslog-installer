#!/usr/bin/env bash
# Instala o actualiza el servidor syslog (VictoriaLogs y vmauth en Docker). Se puede repetir sin perder datos ni claves.
set -euo pipefail

DIR=/opt/syslog
IMAGEN_DEF='victoriametrics/victoria-logs:v1.56.0@sha256:66f069eca6c23ac2480e4344df62e70875834d90659d54897ab8ab46380ab673'
IMAGEN_AUTH_DEF='victoriametrics/vmauth:v1.158.0@sha256:40858d99ad669061db5ef48863f78d13e02edce45c53dcad0e4101ca8a7b3661'
ORIGEN=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

[ "$(id -u)" -eq 0 ] || { echo "Ejecutar como root" >&2; exit 1; }

install -d -m 755 "$DIR"
install -d -m 700 "$DIR/datos" "$DIR/secretos"

# Ajustes: se crean una sola vez; después manda el archivo (ahí se cambia versión, retención o puertos).
# Instalación nueva: el servidor es también la central (panel web). Para sumar un servidor a una central que ya
# existe: NODO_DE=<IP de la central>. ADMIN_IP cambia desde dónde se administra.
# La dirección con la que el servidor sale a la red; «hostname -I» puede dar primero la de Docker.
ip_propia=$(ip -4 route get 192.0.2.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p')
[ -n "$ip_propia" ] || ip_propia=$(hostname -I | awk '{print $1}')
if [ ! -f "$DIR/ajustes.env" ]; then
  if [ -z "${NODO_DE:-}" ]; then
    ADMIN_IP=${ADMIN_IP:-${SSH_CLIENT%% *}}
    if [ -z "$ADMIN_IP" ] && [ -r /dev/tty ]; then
      read -rp "IP del equipo desde el que abrirá el panel web: " ADMIN_IP </dev/tty || true
    fi
    [[ "$ADMIN_IP" =~ ^[0-9a-fA-F.:/]+(,[0-9a-fA-F.:/]+)*$ ]] ||
      { echo "Indique desde qué IP se administra: ADMIN_IP=192.0.2.5" >&2; exit 1; }
  fi
  cat > "$DIR/ajustes.env" <<CFG
IMAGEN=$IMAGEN_DEF
RETENCION=30d
DISCO_MAX_PORCENTAJE=80
ZONA=$(cat /etc/timezone 2>/dev/null || timedatectl show -p Timezone --value 2>/dev/null || echo UTC)
PUERTO_WEB=9428
USUARIO=admin
PUERTO_EMPRESA_INICIAL=5201
EMPRESAS=50
CFG
  if [ -n "${NODO_DE:-}" ]; then
    echo "ALTAS_PERMITIDAS=$NODO_DE" >> "$DIR/ajustes.env"
  else
    printf 'CENTRAL=1\nCENTRAL_PERMITIDAS=%s,%s\nALTAS_PERMITIDAS=%s\n' "$ADMIN_IP" "$ip_propia" "$ip_propia" >> "$DIR/ajustes.env"
  fi
fi
# shellcheck disable=SC1091
. "$DIR/ajustes.env"
# Instalaciones anteriores no tienen estos dos ajustes.
IMAGEN_AUTH=${IMAGEN_AUTH:-$IMAGEN_AUTH_DEF}
PUERTO_INTERNO=${PUERTO_INTERNO:-9429}
# API de altas: solo se instala si ALTAS_PERMITIDAS nombra quién puede usarla.
ALTAS_PERMITIDAS=${ALTAS_PERMITIDAS:-}
PUERTO_ALTAS=${PUERTO_ALTAS:-9430}
# API central (CENTRAL=1 en un solo servidor): reparte los servicios entre los nodos.
CENTRAL=${CENTRAL:-}
PUERTO_CENTRAL=${PUERTO_CENTRAL:-9440}
CENTRAL_PERMITIDAS=${CENTRAL_PERMITIDAS:-}
if [ -n "$CENTRAL" ] && [ -z "$CENTRAL_PERMITIDAS" ]; then
  echo "Con CENTRAL=1 falta CENTRAL_PERMITIDAS (IP desde donde se administra) en $DIR/ajustes.env" >&2
  exit 1
fi

if ! command -v docker >/dev/null || ! docker compose version >/dev/null 2>&1; then
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -qq
  apt-get install -y -qq docker.io docker-compose
fi
systemctl enable --now docker >/dev/null

for s in clave_web clave_interna clave_altas clave_central; do
  [ -s "$DIR/secretos/$s" ] || (umask 077; head -c 24 /dev/urandom | base64 | tr -d '/+=\n' > "$DIR/secretos/$s")
done

# Puerto 514 = inquilino 0 (sin asignar). Puerto PUERTO_EMPRESA_INICIAL+n-1 = inquilino n.
addr=':514'; tenant='0:0'; verdad='true'
for ((n = 1; n <= EMPRESAS; n++)); do
  addr+=",:$((PUERTO_EMPRESA_INICIAL + n - 1))"
  tenant+=",$n:0"
  verdad+=',true'
done

if [ -f "$DIR/docker-compose.yml" ]; then
  install -d -m 700 /root/backups
  extra=""
  [ ! -d "$DIR/central-datos" ] || extra=central-datos
  # shellcheck disable=SC2086
  (umask 077; tar -czf "/root/backups/syslog-config-$(date +%Y%m%d-%H%M%S).tar.gz" -C "$DIR" docker-compose.yml ajustes.env secretos $extra)
fi

{
  cat <<YML
# Generado por install.sh: no editar; cambiar ajustes.env y volver a ejecutar.
services:
  syslog:
    image: $IMAGEN
    container_name: syslog
    restart: unless-stopped
    network_mode: host
    environment:
      TZ: $ZONA
    volumes:
      - ./datos:/datos
      - ./secretos:/secretos:ro
    logging:
      driver: json-file
      options:
        max-size: "20m"
        max-file: "5"
    command:
      - -storageDataPath=/datos
      - -retentionPeriod=$RETENCION
      - -retention.maxDiskUsagePercent=$DISCO_MAX_PORCENTAJE
      - -loggerTimezone=$ZONA
      - -httpListenAddr=127.0.0.1:$PUERTO_INTERNO
      - -httpAuth.username=$USUARIO
      - -httpAuth.password=file:///secretos/clave_web
      - -syslog.timezone=$ZONA
YML
  for k in flags forceFlush forceMerge logNewStreams partitionManage pprof; do
    echo "      - -${k}AuthKey=file:///secretos/clave_interna"
  done
  for p in udp tcp; do
    echo "      - -syslog.listenAddr.$p=$addr"
    echo "      - -syslog.tenantID.$p=$tenant"
    echo "      - -syslog.useRemoteIP.$p=$verdad"
    echo "      - -syslog.useLocalTimestamp.$p=$verdad"
  done
  cat <<YML
  acceso:
    image: $IMAGEN_AUTH
    container_name: syslog-acceso
    restart: unless-stopped
    network_mode: host
    environment:
      TZ: $ZONA
    volumes:
      - ./secretos:/secretos:ro
    logging:
      driver: json-file
      options:
        max-size: "20m"
        max-file: "5"
    command:
      - -auth.config=/secretos/auth.yml
      - -configCheckInterval=5s
      - -httpListenAddr=:$PUERTO_WEB
      - -httpInternalListenAddr=127.0.0.1:8426
YML
  if [ -n "$ALTAS_PERMITIDAS" ]; then
    cat <<YML
  altas:
    build: ./altas
    image: syslog-altas:local
    container_name: syslog-altas
    restart: unless-stopped
    network_mode: host
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    tmpfs: [/tmp]
    environment:
      TZ: $ZONA
      PUERTO_ALTAS: "$PUERTO_ALTAS"
      ALTAS_PERMITIDAS: "$ALTAS_PERMITIDAS"
    volumes:
      - ./secretos:/opt/syslog/secretos
      - ./ajustes.env:/opt/syslog/ajustes.env:ro
    logging:
      driver: json-file
      options:
        max-size: "20m"
        max-file: "5"
YML
  fi
  if [ -n "$CENTRAL" ]; then
    cat <<YML
  central:
    build: ./central
    image: syslog-central:local
    container_name: syslog-central
    restart: unless-stopped
    network_mode: host
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    environment:
      CENTRAL_PUERTO: "$PUERTO_CENTRAL"
      CENTRAL_PERMITIDAS: "$CENTRAL_PERMITIDAS"
    volumes:
      - ./central-datos:/datos
      - ./secretos/clave_central:/secretos/clave_central:ro
    logging:
      driver: json-file
      options:
        max-size: "20m"
        max-file: "5"
YML
  fi
} > "$DIR/docker-compose.yml"

"$ORIGEN/cuentas.sh" generar

if [ -n "$ALTAS_PERMITIDAS" ]; then
  install -d -m 700 "$DIR/altas"
  install -m 644 "$ORIGEN/altas/Dockerfile" "$ORIGEN/altas/altas.py" "$ORIGEN/altas/test_altas.py" "$ORIGEN/cuentas.sh" "$DIR/altas/"
fi

if [ -n "$CENTRAL" ]; then
  install -d -m 700 "$DIR/central" "$DIR/central-datos"
  install -m 644 "$ORIGEN"/central/{Dockerfile,go.mod,*.go} "$DIR/central/"
  install -d -m 700 "$DIR/central/web"
  install -m 644 "$ORIGEN"/central/web/* "$DIR/central/web/"
fi

cd "$DIR"
docker compose up -d --build --remove-orphans
sleep 5
for c in syslog syslog-acceso ${ALTAS_PERMITIDAS:+syslog-altas} ${CENTRAL:+syslog-central}; do
  if [ "$(docker inspect -f '{{.State.Running}} {{.RestartCount}}' "$c")" != "true 0" ]; then
    echo "El contenedor $c no quedó estable:" >&2
    docker logs --tail 30 "$c" >&2
    exit 1
  fi
done

ip=$ip_propia

# La central sin servidores registra este mismo como el primero.
if [ -n "$CENTRAL" ]; then
  pedir_central() { # método ruta [cuerpo]; la clave va por la entrada de curl para que no se vea en los procesos
    printf 'header = "Authorization: Bearer %s"\n' "$(cat "$DIR/secretos/clave_central")" |
      curl -sS --max-time 20 -K - -X "$1" ${3:+-d "$3"} "http://$ip:$PUERTO_CENTRAL$2"
  }
  nodos=$(pedir_central GET /nodos || true)
  case "$nodos" in
    '{"nodos":['*) ;;
    *) echo "AVISO: la central no respondió como se esperaba: $nodos" >&2 ;;
  esac
  if [ "$nodos" = '{"nodos":[]}' ]; then
    r=$(pedir_central POST /nodos "{\"nombre\":\"syslog1\",\"direccion\":\"$ip\",\"url_consulta\":\"http://$ip:$PUERTO_WEB\",\"url_altas\":\"http://$ip:$PUERTO_ALTAS\",\"clave_altas\":\"$(cat "$DIR/secretos/clave_altas")\",\"hasta\":$((EMPRESAS > 2 ? EMPRESAS - 2 : EMPRESAS))}" || true)
    case "$r" in
      *'"nombre":"syslog1"'*) echo "Este servidor quedó registrado en la central como syslog1." ;;
      *) echo "AVISO: no se pudo registrar este servidor; agregarlo desde el panel web. $r" >&2 ;;
    esac
  fi
fi
cat <<FIN

Servidor syslog en marcha.
  Buscador : http://$ip:$PUERTO_WEB/select/vmui/
  Usuario  : $USUARIO
  Clave    : cat $DIR/secretos/clave_web
  Sin asignar : puerto 514 (UDP y TCP)
  Cuentas     : $ORIGEN/cuentas.sh alta N (usuario cN, solo ve la empresa N)
  Empresas    : puertos $PUERTO_EMPRESA_INICIAL a $((PUERTO_EMPRESA_INICIAL + EMPRESAS - 1)) (empresa 1 a $EMPRESAS)
  Registro del servicio: docker logs syslog / docker logs syslog-acceso
FIN
if [ -n "$CENTRAL" ]; then
  echo
  echo "  ABRA AHORA el panel web:  http://$ip:$PUERTO_CENTRAL/"
  echo "  La primera vez pide crear el usuario; después, la primera clave API."
elif [ -n "$ALTAS_PERMITIDAS" ]; then
  echo "  Para sumarlo a la central: panel web, Servidores, Agregar. Dirección $ip; clave de altas: $(cat "$DIR/secretos/clave_altas")"
fi

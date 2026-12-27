# syslog-installer

Servidor syslog central para Debian 13: VictoriaLogs en Docker (imagen oficial, versión fijada).
Recibe MikroTik, OLT y cualquier equipo que hable syslog por UDP o TCP, y se consulta por API.

## Instalar o actualizar

    cd /root/syslog-installer && ./install.sh && ./probar.sh

Los ajustes quedan en `/opt/syslog/ajustes.env` (versión, retención, puertos). Cambiar ahí y volver a
ejecutar `install.sh`. Antes de regenerar, respalda la configuración en `/root/backups/`.
Para subir de versión: cambiar `IMAGEN` (etiqueta y digest). Para volver atrás: poner la anterior.

## Puertos y empresas

| Puerto (UDP y TCP) | Inquilino (`AccountID`) |
|---|---|
| 514 | 0: sin asignar |
| 5201 a 5250 | 1 a 50 (puerto - 5200) |
| 9428 | buscador web (`/select/vmui/`) y API, con usuario y clave |

## Consulta por API

    curl -u admin:CLAVE -H 'AccountID: 1' -H 'ProjectID: 0' \
      http://SERVIDOR:9428/select/logsql/query --data-urlencode 'query=_time:1h' -d limit=100

Cada línea de la respuesta es un JSON con `_time` (hora de llegada), `timestamp` (hora que puso el equipo),
`_msg`, `remote_ip`, `hostname`, `severity`. Seguimiento en vivo: `/select/logsql/tail`.

## Equipos

MikroTik (RouterOS 7.18 o posterior; sin probar todavía en un equipo):

    /system logging action set remote remote=IP_DEL_SERVIDOR remote-port=5201 remote-protocol=udp remote-log-format=syslog
    /system logging add action=remote topics=info

VSOL (según su manual; el formato del mensaje falta comprobarlo con capturas):

    syslog server ip IP_DEL_SERVIDOR port 5201

ZTE y Huawei: comandos pendientes de confirmar en el equipo.

## Avisos

- El puerto no autentica a quien envía. La clave protege la lectura, no la recepción.
- `AccountID` lo elige quien consulta: la clave solo debe tenerla el sistema que separa a las empresas.
- Sin firewall ni HTTPS por ahora; el HTTPS lo pondrá un proxy externo.
- Lo que llegue por UDP con el servidor apagado o reiniciando se pierde.

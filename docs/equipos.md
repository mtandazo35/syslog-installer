# Enviar el syslog de un equipo

Destino: IP del servidor y el **puerto de la empresa** (5200 + número), preferiblemente por UDP.
Un equipo que no permita cambiar el puerto usa el 514 y queda en el inquilino 0.

**Ningún equipo real se ha probado todavía.** Los comandos salen de la documentación indicada.

## MikroTik (RouterOS 7.18 o posterior)

    /system logging action set remote remote=192.0.2.10 remote-port=5201 remote-protocol=udp remote-log-format=syslog
    /system logging add action=remote topics=info
    /system logging add action=remote topics=warning
    /system logging add action=remote topics=error
    /system logging add action=remote topics=critical

El formato por defecto no envía hora ni nombre del equipo, y por TCP el formato `syslog` no separa un
mensaje de otro. Fuente: https://manual.mikrotik.com/docs/diagnostics-monitoring-and-troubleshooting/log/

## VSOL V1600

    configure terminal
    syslog server ip 192.0.2.10 port 5201
    show syslog server

Quitar: `no syslog server`. El formato del mensaje no está documentado.

## ZTE y Huawei OLT

Solo hay fuentes de terceros; confirmar con la ayuda (`?`) del equipo antes de aplicar. En la OLT Huawei no
se encontró cómo cambiar el puerto.

## Linux (rsyslog)

    *.* @192.0.2.10:5201      # UDP; con @@ es TCP

## Comprobar

En el buscador elegir el inquilino (selector de arriba a la izquierda, `N:0`) o consultar por API.
Si no llega nada, en el servidor: `tcpdump -nni any port 5201`.
Antes de interpretar mensajes de una OLT, guardar muestras reales.

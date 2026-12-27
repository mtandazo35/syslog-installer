# Operación

Todo como `root` en el servidor.

| Tarea | Comando |
|---|---|
| Instalar o aplicar cambios | `cd /root/syslog-installer && ./install.sh` |
| Probar | `./probar.sh` (deja mensajes `prueba-*`) |
| Estado | `docker ps` |
| Registro del servicio | `docker logs --tail 50 syslog` |
| Reiniciar | `docker restart syslog` (se pierde el UDP de esos segundos) |
| Ver la clave | `cat /opt/syslog/secretos/clave_web` |
| Disco | `du -sh /opt/syslog/datos; df -h /` |

## Cambiar retención, disco o número de puertos

Editar `/opt/syslog/ajustes.env` y ejecutar `./install.sh`.

## Actualizar la versión

1. `docker pull victoriametrics/victoria-logs:vX.Y.Z` y copiar el digest que muestra.
2. Poner `IMAGEN=...:vX.Y.Z@sha256:...` en `ajustes.env`.
3. `./install.sh && ./probar.sh`.

Para volver atrás, poner la línea anterior (leer antes las notas de la versión: el formato de los datos puede
no admitir la bajada).

## Cambiar la clave

    rm /opt/syslog/secretos/clave_web && ./install.sh && docker restart syslog

Después, actualizarla en los sistemas que consultan.

## Respaldos

`install.sh` guarda la configuración y las claves en `/root/backups/` antes de regenerarlas. **Los registros
no se respaldan.** Si hacen falta, ver las instantáneas por partición en
https://docs.victoriametrics.com/victorialogs/#backup-and-restore

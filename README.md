# syslog-installer

Servidor syslog central multiempresa: VictoriaLogs en Docker sobre Debian 13. Recibe por UDP y TCP,
separa por empresa (un puerto cada una) y se consulta por API.

## Documentación

| Documento | Para qué |
|---|---|
| [docs/arquitectura.md](docs/arquitectura.md) | Cómo está hecho y por qué se decidió así |
| [docs/api.md](docs/api.md) | Cómo consultar los registros desde otro sistema |
| [docs/equipos.md](docs/equipos.md) | Cómo hacer que un equipo envíe su syslog |
| [docs/operacion.md](docs/operacion.md) | Instalar, actualizar, respaldar y diagnosticar |

## Usar este repositorio

Es privado. Con una cuenta de GitHub que tenga acceso:

    gh repo clone mtandazo35/syslog-installer

En un servidor conviene una llave de despliegue de **solo lectura**:

    ssh-keygen -t ed25519 -N '' -f ~/.ssh/id_syslog_installer
    # añadir el .pub en GitHub: repositorio > Settings > Deploy keys (sin permiso de escritura)
    GIT_SSH_COMMAND='ssh -i ~/.ssh/id_syslog_installer -o IdentitiesOnly=yes' \
      git clone git@github.com:mtandazo35/syslog-installer.git /root/syslog-installer

Luego:

    cd /root/syslog-installer && ./install.sh && ./probar.sh

## Archivos

| Archivo | Qué hace |
|---|---|
| `install.sh` | Instala Docker, genera claves y `docker-compose.yml`, levanta el servicio. Se puede repetir |
| `probar.sh` | Comprueba puertos, separación por empresa y acceso con clave |

No hay claves ni datos en el repositorio: se generan en el servidor.

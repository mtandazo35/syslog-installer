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

## Instalación rápida

En un Debian 13 (amd64), como `root`:

    wget -qO- https://raw.githubusercontent.com/mtandazo35/syslog-installer/main/instalar.sh | bash

Instala Docker, levanta el servicio y muestra la dirección y dónde leer la clave. Volver a ejecutarlo
actualiza el código y conserva ajustes, claves y registros. Para comprobar:

    /root/syslog-installer/probar.sh

> **No exponer a internet sin firewall:** la recepción no autentica y el buscador va sin HTTPS.

Manual, clonando:

    git clone https://github.com/mtandazo35/syslog-installer.git
    cd syslog-installer && ./install.sh && ./probar.sh

## Archivos

| Archivo | Qué hace |
|---|---|
| `instalar.sh` | Instalador rápido: descarga el proyecto y ejecuta `install.sh` |
| `install.sh` | Instala Docker, genera claves y `docker-compose.yml`, levanta el servicio. Se puede repetir |
| `probar.sh` | Comprueba puertos, separación por empresa y acceso con clave |

No hay claves ni datos en el repositorio: se generan en el servidor.

## Licencia

[MIT](LICENSE). VictoriaLogs es un proyecto aparte, con licencia Apache 2.0.

## Cuentas de consulta

Cada empresa puede tener un acceso propio que solo lee lo suyo (lo aplica vmauth, no la aplicación que consulta):

    ./cuentas.sh alta 1     # usuario c1, inquilino 1 (puerto 5201)
    ./cuentas.sh baja 1
    ./cuentas.sh lista

El envío por syslog no tiene contraseña: quien alcance un puerto puede escribir en esa empresa (no leer).

### Altas por API

Para que otro sistema cree las cuentas, poner en `/opt/syslog/ajustes.env` quién puede pedirlo y repetir `./install.sh`:

    ALTAS_PERMITIDAS=192.0.2.20     # IP o redes, separadas por comas; vacío = sin API
    PUERTO_ALTAS=9430

    curl -X PUT    -H "Authorization: Bearer $(cat /opt/syslog/secretos/clave_altas)" http://SERVIDOR:9430/cuentas/1 -d '{"clave":"..."}'
    curl -X DELETE -H "Authorization: Bearer ..." http://SERVIDOR:9430/cuentas/1
    curl           -H "Authorization: Bearer ..." http://SERVIDOR:9430/cuentas

La cuenta queda activa en unos 5 segundos. Va por HTTP: usarla solo por red privada o túnel.

Para qué se usa vmauth y cómo está montado: [docs/acceso.md](docs/acceso.md).

## Varios servidores

Una instalación nueva queda como central: abrir `http://SERVIDOR:9440/` y crear el usuario.

Uno de los servidores puede ser además la **API central**: tu sistema habla solo con ella, pide servicios (cada uno con
su llave) y ella los reparte entre los servidores. Cómo instalarla, agregar servidores y consumirla:
[docs/central.md](docs/central.md).

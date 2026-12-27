# Arquitectura

    OLT, MikroTik u otro equipo
        |  syslog UDP/TCP, puerto de su empresa
        v
    VictoriaLogs (un contenedor, red del servidor)  --->  /opt/syslog/datos
        ^
        |  HTTP :9428, usuario y clave, cabecera AccountID
    Sistema que consume (usuarios, empresas y permisos)

El servidor solo recibe, guarda y responde. Usuarios, empresas y permisos los lleva el sistema que lo consume.

## Puertos y separación

| Puerto (UDP y TCP) | `AccountID` |
|---|---|
| 514 | 0: sin asignar |
| 5201 a 5250 | 1 a 50 (puerto menos 5200) |
| 9428 | API y buscador web |

`ProjectID` es siempre 0. El puerto decide la empresa, así que dos empresas detrás de la misma IP pública
no se mezclan. Los 50 puertos quedan abiertos desde la instalación: dar de alta una empresa no reinicia
nada.

## Decisiones

| Decisión | Motivo |
|---|---|
| VictoriaLogs | Un solo programa, recibe syslog, guarda la IP de origen, separa por inquilino, tiene API. Apache 2.0 |
| No Graylog | Trae usuarios y panel propios, que aquí no hacen falta, y su licencia (SSPL) limita ofrecerlo como servicio |
| Versión 1.56.0 fijada por digest | Estable y con más de dos semanas al instalar. La línea LTS es de pago |
| Imagen oficial, no Alpine | Alpine no ahorra memoria y obliga a mantener una imagen propia |
| `network_mode: host` | Evita un intermediario de Docker por cada uno de los puertos publicados |
| Hora de llegada como `_time` | El reloj de los equipos puede estar mal; la hora del equipo queda en `timestamp` |
| Borrado desactivado | La API de borrado no se activa (`-delete.enable` ausente) |

## Qué genera el instalador en `/opt/syslog`

| Ruta | Contenido |
|---|---|
| `ajustes.env` | Imagen, retención (30 días), tope de disco (80 %), zona, puertos. Es lo único que se edita |
| `docker-compose.yml` | Generado; no editar |
| `secretos/clave_web` | Clave de la API y el buscador (usuario `admin`) |
| `secretos/clave_interna` | Clave de las rutas internas del programa |
| `datos/` | Registros |

## Límites conocidos

- El puerto **no autentica** al emisor: quien llegue a él puede enviar mensajes falsos.
- La clave abre **todos** los inquilinos: solo debe tenerla el sistema que consume, nunca el navegador del cliente.
- Sin HTTPS ni firewall todavía; el HTTPS lo pondrá un proxy externo.
- Lo que llegue por UDP con el servidor apagado o reiniciando se pierde. No hay segundo servidor.
- La 1.56.0 no trae la corrección GHSA-xf94-7395-3395 (cross-origin en rutas internas y de borrado);
  subir de versión a partir del 2027-01-08.
- Probado solo con mensajes de prueba: falta verlo con equipos reales y medir con volumen.

# API central: varios servidores de syslog

El sistema cliente habla **solo con la central**. Los equipos envían **directo** al servidor que la central les asignó.

    Sistema cliente ──► central :9440 ──► servidor 1 (:9430 altas, :9428 consulta)
                                     └──► servidor 2 ...
    Equipos ── syslog ──► su servidor, puerto asignado

Si la central cae, los registros se siguen guardando; no se puede consultar ni dar altas.

## Cómo funciona cada servidor

Un servidor es una máquina (VPS o virtual) con estos contenedores. Dar de alta un servicio **no crea contenedores**.

| Contenedor | En qué servidores | Puertos | Qué hace |
|---|---|---|---|
| `syslog` | Todos | 514 y 5201-5250 (UDP/TCP) | Recibe y guarda; cada puerto es un espacio separado |
| `syslog-acceso` | Todos | 9428 | Exige usuario y clave, y limita a un espacio |
| `syslog-altas` | Todos | 9430 | La central crea y borra cuentas; informa cupo y disco |
| `syslog-central` | Solo uno | 9440 | La API que consume tu sistema |

## Instalar

**Instalación nueva** (un solo comando; queda todo listo para el navegador):

    wget -qO- https://raw.githubusercontent.com/mtandazo35/syslog-installer/main/instalar.sh | bash

Instala el servidor de logs y la central, autoriza la IP desde la que se conectó por SSH (o la que pida; se puede fijar
con `ADMIN_IP=…`) y se registra como primer servidor. Al abrir `http://SERVIDOR:9440/` pide crear el usuario y ofrece
crear la primera clave API.

**Sumar otro servidor** a la central:

    wget -qO- https://raw.githubusercontent.com/mtandazo35/syslog-installer/main/instalar.sh | NODO_DE=192.0.2.10 bash

Al terminar muestra la dirección y la clave de altas que se escriben en el panel, en Servidores → Agregar.

## Ajustes a mano

Todos los servidores se instalan igual (`install.sh`). En `/opt/syslog/ajustes.env`:

| Dónde | Ajuste |
|---|---|
| Cada servidor | `ALTAS_PERMITIDAS=<IP de la central>` |
| Solo el que además es central | `CENTRAL=1` y `CENTRAL_PERMITIDAS=<IP desde donde se administra>` |

Volver a ejecutar `install.sh`. La **clave maestra** queda en `secretos/clave_central`.

## Panel web

En `http://SERVIDOR:9440/`, desde una IP de `CENTRAL_PERMITIDAS`. La primera vez pide crear el usuario (contraseña de 12
caracteres o más); hacerlo nada más instalar. Desde ahí se crean, rotan y revocan las claves API, se agregan y cierran
servidores, se suspenden servicios y se ve el historial. No hace falta la consola para el uso diario.

Cinco contraseñas erróneas bloquean esa IP un minuto. La sesión dura 8 horas y se pierde al reiniciar la central.
Sin HTTPS la contraseña viaja sin cifrar: usarlo solo en red privada o detrás de un proxy con TLS (con proxy, la IP que
se comprueba es la del proxy).

## Claves y tokens

| Credencial | Quién la usa | Qué permite |
|---|---|---|
| Clave maestra | Solo quien administra la central, en el servidor | Todo: servidores, tokens y servicios |
| Token de API (`sct_…`) | Cada sistema que consume | Solo `/servicios` |
| Llave de un servicio | Quien lee los registros de ese servicio | Solo consultar ese servicio |

No copiar la clave maestra a otros sistemas. En el servidor de la central:

    ./token.sh crear mi-sistema        # lo muestra una sola vez
    ./token.sh crear temporal 30       # caduca en 30 días
    ./token.sh lista                   # nombre, fecha, caducidad y último uso
    ./token.sh revocar t0123456789     # deja de valer al instante

Para cambiar un token sin cortes: crear otro, ponerlo en el sistema y revocar el anterior. El token también exige una
IP de `CENTRAL_PERMITIDAS`.

## Registrar un servidor

    C=http://192.0.2.10:9440
    A="Authorization: Bearer $CLAVE_CENTRAL"
    curl -H "$A" $C/nodos -d '{"nombre":"syslog1","direccion":"192.0.2.10",
      "url_consulta":"http://192.0.2.10:9428","url_altas":"http://192.0.2.10:9430",
      "clave_altas":"<secretos/clave_altas de ese servidor>"}'

`desde` y `hasta` (opcionales) limitan los números que usa la central, si otro sistema crea cuentas en ese servidor.

## Rutas

| Ruta | Qué hace |
|---|---|
| `GET/POST /tokens`, `DELETE /tokens/{id}` | Tokens de API (clave maestra) |
| `GET /nodos` | Servidores (clave maestra) —, si responden, servicios y disco libre |
| `PATCH /nodos/{nombre}` `{"cerrado":true}` | Deja de recibir servicios nuevos |
| `DELETE /nodos/{nombre}` | Solo si no tiene servicios |
| `POST /servicios` `{"cuenta":"…","nombre":"…"}` | Crea; devuelve dirección, puerto, usuario y **llave (una sola vez)** |
| `GET /servicios` (`?cuenta=`, `?ultimo_log=1`) | Lista y estado |
| `POST /servicios/{id}/rotar` | Llave nueva; la anterior deja de valer |
| `POST /servicios/{id}/suspender`, `/activar` | Corta o devuelve la consulta. `activar` recrea la cuenta en el servidor |
| `DELETE /servicios/{id}` | Baja. Si el servidor no responde, el acceso ya queda cortado; repetir |
| `/select/logsql/*` | Consulta, con usuario y llave del servicio (autenticación básica) |

Administración: IP de `CENTRAL_PERMITIDAS` y clave maestra; `/servicios` admite además un token.

## Consumir la API desde tu sistema

Direcciones y claves de ejemplo. El token y las llaves se usan **desde el servidor** de tu sistema,
nunca desde el navegador, y se guardan cifradas.

### 1. Pedir un servicio

    curl -X POST http://192.0.2.10:9440/servicios -H "Authorization: Bearer $TOKEN" \
      -d '{"cuenta":"empresa-ejemplo","nombre":"syslog"}'

Respuesta `201`:

    {"servicio":{"id":"s0000000000000000","cuenta":"empresa-ejemplo","nombre":"syslog","estado":"activo",
                 "nodo":"syslog1","direccion":"192.0.2.10","puerto":5226,"creado":"2027-01-01T00:00:00Z"},
     "usuario":"s0000000000000000","clave":"LLAVE-DE-EJEMPLO"}

Guardar `usuario`, `clave`, `direccion` y `puerto`. **La llave no se puede volver a pedir**: si se pierde, `rotar`.

### 2. Apuntar el equipo

En la OLT, el servidor de syslog es `direccion` y `puerto` (UDP o TCP). El equipo no lleva llave.

### 3. Leer los registros

    curl -u "$USUARIO:$LLAVE" http://192.0.2.10:9440/select/logsql/query \
      --data-urlencode 'query=_time:1h | sort by (_time)' -d limit=500

Responde una línea JSON por registro. Filtros, campos y resúmenes: [api.md](api.md) (aquí no hacen falta las
cabeceras `AccountID`: el servicio las fija).

Para recoger solo lo nuevo, guardar el `_time` del último registro y pedir desde ahí con `-d start=…`, descartando los
repetidos. Un registro puede tardar unos segundos en aparecer.

### 4. Administrar

    curl -H "Authorization: Bearer $TOKEN" "http://192.0.2.10:9440/servicios?ultimo_log=1"
    curl -X POST -H "Authorization: Bearer $TOKEN" http://192.0.2.10:9440/servicios/$ID/rotar
    curl -X DELETE -H "Authorization: Bearer $TOKEN" http://192.0.2.10:9440/servicios/$ID

Una cuenta recién creada o reactivada puede tardar hasta 5 segundos en poder consultar.

### Errores

Los de la central llegan como `{"error":"…"}`.

| Código | Significa | Qué hacer |
|---|---|---|
| 400 | Cuerpo o consulta mal escritos | Corregir |
| 401 | Clave o llave incorrecta | No reintentar en bucle |
| 403 | IP no permitida, o servicio suspendido | Revisar `CENTRAL_PERMITIDAS` o el estado |
| 404 | No existe | |
| 409 | La operación no cabe en el estado actual | |
| 502 | El servidor de registros no responde | Reintentar más tarde; en una baja, repetirla |
| 503 | No hay servidor con sitio | Abrir o agregar un servidor |

## Reparto

Recibe el servidor abierto con **menos servicios** (a igualdad, más disco libre) y al menos 25 % de disco libre.
Un número dado de baja no se reutiliza en 31 días, porque sus registros siguen guardados.

## Qué se guarda

`/opt/syslog/central-datos/estado.json` (de las llaves y tokens solo su huella; las claves internas y de altas de los
servidores van tal cual, así que ese archivo es secreto) y `auditoria.log`. Respaldar esa carpeta.

## Límites

- El envío de syslog no lleva llave: la llave protege la consulta.
- Un servicio no cambia de servidor solo; moverlo implica reconfigurar sus equipos.
- No hay copia de los registros en un segundo servidor.
- No hay cupo de disco por servicio.
- HTTP sin cifrar: solo red privada o detrás de un proxy con TLS.

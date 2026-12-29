# API central: varios servidores de syslog

El sistema cliente habla **solo con la central**. Los equipos envían **directo** al servidor que la central les asignó.

    Sistema cliente ──► central :9440 ──► servidor 1 (:9430 altas, :9428 consulta)
                                     └──► servidor 2 ...
    Equipos ── syslog ──► su servidor, puerto asignado

Si la central cae, los registros se siguen guardando; no se puede consultar ni dar altas.

## Instalar

Todos los servidores se instalan igual (`install.sh`). En `/opt/syslog/ajustes.env`:

| Dónde | Ajuste |
|---|---|
| Cada servidor | `ALTAS_PERMITIDAS=<IP de la central>` |
| Solo el que además es central | `CENTRAL=1` y `CENTRAL_PERMITIDAS=<IP desde donde se administra>` |

Volver a ejecutar `install.sh`. La clave de administración queda en `secretos/clave_central`.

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
| `GET /nodos` | Servidores, si responden, servicios y disco libre |
| `PATCH /nodos/{nombre}` `{"cerrado":true}` | Deja de recibir servicios nuevos |
| `DELETE /nodos/{nombre}` | Solo si no tiene servicios |
| `POST /servicios` `{"cuenta":"…","nombre":"…"}` | Crea; devuelve dirección, puerto, usuario y **llave (una sola vez)** |
| `GET /servicios` (`?cuenta=`, `?ultimo_log=1`) | Lista y estado |
| `POST /servicios/{id}/rotar` | Llave nueva; la anterior deja de valer |
| `POST /servicios/{id}/suspender`, `/activar` | Corta o devuelve la consulta. `activar` recrea la cuenta en el servidor |
| `DELETE /servicios/{id}` | Baja. Si el servidor no responde, el acceso ya queda cortado; repetir |
| `/select/logsql/*` | Consulta, con usuario y llave del servicio (autenticación básica) |

Las rutas de administración exigen la clave y una IP de `CENTRAL_PERMITIDAS`.

## Reparto

Recibe el servidor abierto con **menos servicios** (a igualdad, más disco libre) y al menos 25 % de disco libre.
Un número dado de baja no se reutiliza en 31 días, porque sus registros siguen guardados.

## Qué se guarda

`/opt/syslog/central-datos/estado.json` (de la llave solo su huella; las claves internas y de altas de los
servidores van tal cual, así que ese archivo es secreto) y `auditoria.log`. Respaldar esa carpeta.

## Límites

- El envío de syslog no lleva llave: la llave protege la consulta.
- Un servicio no cambia de servidor solo; moverlo implica reconfigurar sus equipos.
- No hay copia de los registros en un segundo servidor.
- No hay cupo de disco por servicio.
- HTTP sin cifrar: solo red privada o detrás de un proxy con TLS.

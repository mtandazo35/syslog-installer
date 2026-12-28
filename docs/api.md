# Consultar los registros por API

Un sistema que atiende a varias empresas usa **una cuenta por empresa** (`cuentas.sh alta N`, usuario `cN`): el servidor
fija el inquilino y las cabeceras que envíe el cliente no cuentan. Esas cuentas solo llegan a `/select/logsql/*`
(query, tail, hits, stats_query, stats_query_range, field_names, field_values, streams). Lo de abajo, con `admin`, es
para administrar el servidor.

Base `http://SERVIDOR:9428`, autenticación básica (usuario `admin`) y dos cabeceras que eligen la empresa:

    AccountID: <número de empresa>     # 0 = sin asignar
    ProjectID: 0

Sin las cabeceras se consulta el inquilino 0. Para los ejemplos:

    B=http://192.0.2.10:9428/select/logsql
    AUTH="admin:$CLAVE"            # la clave nunca va en el código ni en el repositorio
    H=(-H 'AccountID: 1' -H 'ProjectID: 0')

## Listar

    curl -u "$AUTH" "${H[@]}" $B/query -d 'query=_time:1h | sort by (_time) desc' -d limit=100

Responde **una línea JSON por registro** (no un arreglo); sin resultados, cuerpo vacío con 200.
Paginación: `limit` y `offset`. Sin `sort` no hay orden garantizado.

Rango exacto:

    curl -u "$AUTH" "${H[@]}" $B/query -d 'query=*' \
      -d start=2027-01-01T00:00:00-05:00 -d end=2027-01-02T00:00:00-05:00

## Filtros (LogsQL, se escriben dentro de `query`)

| Quiero | Filtro |
|---|---|
| Un equipo | `remote_ip:="192.0.2.20"` |
| Error o peor | `severity:<=3` |
| Una palabra del mensaje | `LOS` |
| Combinar | `_time:1d severity:<=4 remote_ip:="192.0.2.20"` |

Si el texto viene de un usuario, escaparlo como cadena entre comillas; no concatenarlo sin más.

## Campos

| Campo | Contenido |
|---|---|
| `_time` | Hora de llegada (UTC) |
| `timestamp` | Hora que puso el equipo |
| `_msg` | Mensaje |
| `remote_ip` | IP desde la que llegó |
| `hostname`, `app_name` | Lo que declare el equipo (no es de fiar como identidad) |
| `severity`, `level`, `facility`, `priority` | Según el `<PRI>` del mensaje |

Un mensaje mal formado puede llegar sin algunos campos, incluso sin `_msg`.

## Resúmenes

    # Último mensaje y total por equipo
    curl -u "$AUTH" "${H[@]}" $B/query -d 'query=_time:1d | stats by (remote_ip) count() total, max(_time) ultimo'

    # Cantidad por hora (devuelve JSON con hits, timestamps y values)
    curl -u "$AUTH" "${H[@]}" $B/hits -d 'query=_time:1d' -d step=1h

    # IP que han enviado
    curl -u "$AUTH" "${H[@]}" $B/field_values -d 'query=_time:1d' -d field=remote_ip

## En vivo

    curl -N -u "$AUTH" "${H[@]}" $B/tail -d 'query=*'

La conexión queda abierta y entrega los registros según llegan (probada la conexión, no con tráfico real).

## Errores

| Código | Significa |
|---|---|
| 401 | Usuario o clave incorrectos |
| 400 | Consulta mal escrita; el cuerpo dice dónde |

## Qué debe hacer el sistema que consume

1. Guardar por empresa su número de inquilino (puerto = 5200 + número).
2. Sacar `AccountID` de la sesión del usuario, **nunca** de un dato que llegue del navegador.
3. Llamar desde el servidor, con plazo de espera, y tratar el servidor de syslog como algo que puede no estar.
4. No disparar acciones automáticas a partir de un mensaje: no están autenticados.

Referencia: https://docs.victoriametrics.com/victorialogs/querying/

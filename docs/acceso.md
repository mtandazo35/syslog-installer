# Acceso por cuenta con vmauth

## Para qué

Un mismo servidor de syslog sirve a varias empresas. VictoriaLogs ya guarda cada una aparte (un inquilino por
puerto), pero para consultar tiene **una sola clave**, y quien la tiene elige el inquilino con una cabecera. La
separación dependería de que la aplicación que consulta nunca se equivoque.

[vmauth](https://docs.victoriametrics.com/victoriametrics/vmauth/) es el proxy de autenticación oficial de
VictoriaMetrics. Puesto delante, da a cada empresa **su usuario y su clave**, y es el servidor quien fija el inquilino.
Aunque la aplicación tenga un fallo, o alguien obtenga la clave de una empresa, no puede leer las demás.

## Cómo está montado

    equipos ── syslog 514 / 5201-5250 (UDP y TCP) ──────────────► VictoriaLogs (guarda)
                                                                        ▲ 127.0.0.1:9429
    quien consulta ── HTTP :9428, usuario y clave ──► vmauth ──────────┘
    plataforma     ── HTTP :9430, clave de altas  ──► altas ── cuentas.sh ── auth.yml (vmauth lo relee)

| Contenedor | Escucha | Qué hace |
|---|---|---|
| `syslog` | 514, 5201-5250; API solo en `127.0.0.1:9429` | VictoriaLogs: recibe y guarda |
| `syslog-acceso` | `:9428`; interno solo en `127.0.0.1:8426` | vmauth: autentica y reenvía |
| `syslog-altas` (opcional) | `:9430` | Alta y baja de cuentas por API |

Los registros **no** pasan por vmauth: los equipos envían directo a VictoriaLogs.

## Qué puede cada usuario

| Usuario | Alcance |
|---|---|
| `cN` (cuenta N, puerto 5200 + N) | Solo `/select/logsql/` (query, tail, hits, stats_query, stats_query_range, field_names, field_values, streams) del inquilino N |
| `admin` | Todo, incluido el buscador web: es para administrar el servidor y no se entrega a nadie |

Para una cuenta, vmauth **sobrescribe** `AccountID` y `ProjectID` (lo que mande el cliente no cuenta) y cambia sus
credenciales por las internas, que la cuenta nunca ve. Cualquier otra ruta responde 400; sin clave o con clave ajena,
401.

## Cómo se genera

`cuentas.sh` es el único que escribe la configuración: una clave por archivo en `/opt/syslog/secretos/cuentas/N`, y de
ahí `secretos/auth.yml`, que vmauth relee cada 5 segundos. No editar `auth.yml` a mano.

    ./cuentas.sh alta 1      # usuario c1; la clave se lee de la entrada estándar o se genera
    ./cuentas.sh baja 1
    ./cuentas.sh lista

La API de altas usa ese mismo guion (ver el README). Solo se instala si `ALTAS_PERMITIDAS` dice quién puede usarla, y
exige además la clave de `secretos/clave_altas`.

Con varios servidores, ver [central.md](central.md).

## Lo que no protege

- **El envío.** El syslog no lleva contraseña: quien alcance un puerto puede escribir mensajes falsos en esa empresa
  (no leer). Se limita filtrando por IP de origen en cada puerto.
- **El transporte.** 9428 y 9430 van por HTTP: usarlos solo por red privada o túnel, o poner TLS delante.
- **Un número reutilizado** hereda los registros que aún no hayan caducado (30 días por defecto).

## Comprobar

`./probar.sh` crea dos cuentas temporales y verifica que ninguna lee la otra, que la cabecera no sirve para cambiar de
inquilino, que las rutas de administración están cerradas y que una baja deja de entrar.

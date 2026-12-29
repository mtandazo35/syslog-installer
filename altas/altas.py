"""Altas y bajas de cuentas de consulta por HTTP. Solo eso: la cuenta la crea cuentas.sh.

PUT /cuentas/N {"clave": "..."}   DELETE /cuentas/N   GET /cuentas   GET /estado (capacidad y disco)
Exige Authorization: Bearer <clave_altas> y que la IP de origen esté en ALTAS_PERMITIDAS.
"""
import hmac
import ipaddress
import json
import os
import re
import shutil
import subprocess
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

RUTA = re.compile(r"/cuentas/([1-9][0-9]{0,3})")
CLAVE = re.compile(r"[A-Za-z0-9_-]{16,128}")


def redes(texto):
    lista = [ipaddress.ip_network(x.strip()) for x in texto.split(",") if x.strip()]
    if not lista or any(r.prefixlen == 0 for r in lista):
        raise ValueError("ALTAS_PERMITIDAS debe nombrar IP o redes concretas")
    return lista


def capacidad(base):
    """Puertos, cupo y disco del servidor, para que la central elija dónde crear."""
    ajustes = {}
    with open(os.path.join(base, "ajustes.env"), encoding="utf-8") as f:
        for linea in f:
            nombre, hay, valor = linea.strip().partition("=")
            if hay:
                ajustes[nombre] = valor
    disco = shutil.disk_usage(os.path.join(base, "secretos"))  # mismo disco que los datos
    return {"puerto_inicial": int(ajustes["PUERTO_EMPRESA_INICIAL"]), "cuentas_max": int(ajustes["EMPRESAS"]),
            "disco_libre": disco.free, "disco_total": disco.total}


def crear(direccion, token, permitidas, guion, base="/opt/syslog"):
    if len(token) < 24:
        raise ValueError("clave_altas demasiado corta")

    def cuentas(*args, entrada=""):
        return subprocess.run(["bash", guion, *args], input=entrada, capture_output=True, text=True, timeout=30)

    class Peticion(BaseHTTPRequestHandler):
        timeout = 10
        server_version = "altas"
        sys_version = ""

        def responder(self, codigo, cuerpo):
            datos = json.dumps(cuerpo).encode()
            self.send_response(codigo)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(datos)))
            self.end_headers()
            self.wfile.write(datos)

        def permitido(self):
            origen = ipaddress.ip_address(self.client_address[0])
            if not any(origen in r for r in permitidas):
                self.responder(403, {"error": "origen no permitido"})
                return False
            recibido = self.headers.get("Authorization", "")
            if not hmac.compare_digest(recibido.encode("utf-8", "replace"), ("Bearer " + token).encode()):
                self.responder(401, {"error": "clave incorrecta"})
                return False
            return True

        def terminar(self, proceso, cuerpo):
            if proceso.returncode == 2:
                return self.responder(400, {"error": proceso.stderr.strip()})
            if proceso.returncode != 0:
                print("cuentas.sh falló:", proceso.stderr.strip(), flush=True)
                return self.responder(500, {"error": "no se pudo aplicar"})
            return self.responder(200, cuerpo)

        def do_GET(self):
            if not self.permitido():
                return
            if self.path not in ("/cuentas", "/estado"):
                return self.responder(404, {"error": "no existe"})
            p = cuentas("lista")
            cuerpo = {"cuentas": [int(x[1:]) for x in p.stdout.split() if x.startswith("c")]}
            if self.path == "/estado":
                try:
                    cuerpo.update(capacidad(base))
                except (OSError, KeyError, ValueError) as e:
                    print("estado:", e, flush=True)
                    return self.responder(500, {"error": "no se pudo leer el estado"})
            self.terminar(p, cuerpo)

        def do_PUT(self):
            if not self.permitido():
                return
            m = RUTA.fullmatch(self.path)
            if not m:
                return self.responder(404, {"error": "no existe"})
            try:
                largo = int(self.headers.get("Content-Length", ""))
                if not 0 < largo <= 512:
                    raise ValueError
                clave = json.loads(self.rfile.read(largo))["clave"]
                if not isinstance(clave, str) or not CLAVE.fullmatch(clave):
                    raise ValueError
            except (ValueError, KeyError, TypeError):
                return self.responder(400, {"error": "cuerpo no válido: clave de 16 a 128 letras, números, - o _"})
            n = m.group(1)
            self.terminar(cuentas("alta", n, entrada=clave + "\n"), {"usuario": "c" + n})

        def do_DELETE(self):
            if not self.permitido():
                return
            m = RUTA.fullmatch(self.path)
            if not m:
                return self.responder(404, {"error": "no existe"})
            self.terminar(cuentas("baja", m.group(1)), {"ok": True})

    return ThreadingHTTPServer(direccion, Peticion)


if __name__ == "__main__":
    with open("/opt/syslog/secretos/clave_altas", encoding="utf-8") as f:
        secreto = f.read().strip()
    crear(("0.0.0.0", int(os.environ.get("PUERTO_ALTAS", "9430"))), secreto,
          redes(os.environ.get("ALTAS_PERMITIDAS", "")), "/app/cuentas.sh").serve_forever()

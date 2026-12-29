import json
import os
import subprocess
import tempfile
import threading
import unittest
import urllib.error
import urllib.request

import altas

TOKEN = "t" * 32
FALSO = '''#!/usr/bin/env bash
case "$1" in
  alta) [ "$2" -le 50 ] || { echo "Número no válido" >&2; exit 2; }; read -r k; echo "$2 $k" >> "$REGISTRO" ;;
  baja) echo "baja $2" >> "$REGISTRO" ;;
  lista) echo c3; echo c7 ;;
esac
'''


class Altas(unittest.TestCase):
    def servir(self, permitidas="127.0.0.1"):
        d = tempfile.mkdtemp()
        guion, self.registro = os.path.join(d, "g.sh"), os.path.join(d, "r")
        with open(guion, "w", newline="\n") as f:
            f.write(FALSO)
        os.environ["REGISTRO"] = self.registro
        os.mkdir(os.path.join(d, "secretos"))
        with open(os.path.join(d, "ajustes.env"), "w") as f:
            f.write("PUERTO_EMPRESA_INICIAL=5201\nEMPRESAS=50\n")
        s = altas.crear(("127.0.0.1", 0), TOKEN, altas.redes(permitidas), guion, d)
        threading.Thread(target=s.serve_forever, daemon=True).start()
        self.addCleanup(s.server_close)
        self.addCleanup(s.shutdown)
        self.base = "http://127.0.0.1:%d" % s.server_port

    def pedir(self, metodo, ruta, cuerpo=None, token=TOKEN):
        r = urllib.request.Request(self.base + ruta, method=metodo,
                                   data=None if cuerpo is None else json.dumps(cuerpo).encode(),
                                   headers={"Authorization": "Bearer " + token})
        try:
            with urllib.request.urlopen(r, timeout=5) as resp:
                return resp.status, json.load(resp)
        except urllib.error.HTTPError as e:
            return e.code, json.load(e)

    def anotado(self):
        if not os.path.exists(self.registro):
            return ""
        with open(self.registro) as f:
            return f.read()

    def test_alta_lista_y_baja(self):
        self.servir()
        self.assertEqual(self.pedir("PUT", "/cuentas/3", {"clave": "a" * 24}), (200, {"usuario": "c3"}))
        self.assertEqual(self.pedir("GET", "/cuentas"), (200, {"cuentas": [3, 7]}))
        self.assertEqual(self.pedir("DELETE", "/cuentas/3")[0], 200)
        self.assertEqual(self.anotado(), "3 " + "a" * 24 + "\nbaja 3\n")

    def test_estado(self):
        self.servir()
        codigo, e = self.pedir("GET", "/estado")
        self.assertEqual((codigo, e["cuentas"], e["puerto_inicial"], e["cuentas_max"]), (200, [3, 7], 5201, 50))
        self.assertGreater(e["disco_total"], 0)
        self.assertEqual(self.pedir("GET", "/estado", token="otra")[0], 401)

    def test_clave_de_acceso_incorrecta(self):
        self.servir()
        self.assertEqual(self.pedir("PUT", "/cuentas/3", {"clave": "a" * 24}, token="otra")[0], 401)
        self.assertEqual(self.anotado(), "")

    def test_origen_no_permitido(self):
        self.servir("192.0.2.1")
        self.assertEqual(self.pedir("GET", "/cuentas")[0], 403)

    def test_entradas_no_validas(self):
        self.servir()
        for cuerpo in ({"clave": "corta"}, {"clave": 'a"\nusers:' + "a" * 20}, {}, [1], {"clave": "a" * 600}):
            self.assertEqual(self.pedir("PUT", "/cuentas/3", cuerpo)[0], 400, cuerpo)
        for ruta in ("/cuentas/0", "/cuentas/x", "/cuentas/3/..", "/otra"):
            self.assertEqual(self.pedir("DELETE", ruta)[0], 404, ruta)
        self.assertEqual(self.pedir("PUT", "/cuentas/99", {"clave": "a" * 24})[0], 400)
        self.assertEqual(self.anotado(), "")

    def test_redes_abiertas_no_valen(self):
        for texto in ("", "0.0.0.0/0"):
            with self.assertRaises(ValueError):
                altas.redes(texto)


@unittest.skipUnless(hasattr(os, "geteuid") and os.geteuid() == 0, "cuentas.sh exige root")
class GuionReal(unittest.TestCase):
    def test_lista_vacia_alta_y_baja(self):
        aqui = os.path.dirname(os.path.abspath(__file__))
        guion = os.path.join(aqui, "cuentas.sh")
        if not os.path.exists(guion):
            guion = os.path.join(aqui, "..", "cuentas.sh")
        d = tempfile.mkdtemp()
        os.mkdir(os.path.join(d, "secretos"))
        with open(os.path.join(d, "ajustes.env"), "w") as f:
            f.write("USUARIO=admin\nPUERTO_EMPRESA_INICIAL=5201\nEMPRESAS=50\n")
        with open(os.path.join(d, "secretos", "clave_web"), "w") as f:
            f.write("x" * 24)

        def correr(*args, entrada=""):
            p = subprocess.run(["bash", guion, *args], input=entrada, capture_output=True, text=True,
                               env=dict(os.environ, SYSLOG_DIR=d))
            self.assertEqual(p.returncode, 0, p.stderr)
            return p.stdout.split()

        self.assertEqual(correr("lista"), [])
        correr("alta", "3", entrada="a" * 24 + "\n")
        self.assertEqual(correr("lista"), ["c3"])
        correr("baja", "3")
        self.assertEqual(correr("lista"), [])


if __name__ == "__main__":
    unittest.main()

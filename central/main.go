// Central de syslog: una sola API para el sistema cliente y varios servidores detrás.
package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

func entorno(nombre, defecto string) string {
	if v := os.Getenv(nombre); v != "" {
		return v
	}
	return defecto
}

// redes admite IP sueltas o prefijos; nunca «todo el mundo».
func redes(texto string) ([]netip.Prefix, error) {
	var l []netip.Prefix
	for _, t := range strings.Split(texto, ",") {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		p, err := netip.ParsePrefix(t)
		if err != nil {
			a, e := netip.ParseAddr(t)
			if e != nil {
				return nil, errors.New("dirección no válida: " + t)
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		if p.Bits() == 0 {
			return nil, errors.New("hay que nombrar IP o redes concretas")
		}
		l = append(l, p.Masked())
	}
	if len(l) == 0 {
		return nil, errors.New("falta CENTRAL_PERMITIDAS")
	}
	return l, nil
}

func auditoria(ruta string) (func(accion, objeto, origen string), error) {
	f, err := os.OpenFile(ruta, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	return func(accion, objeto, origen string) {
		mu.Lock()
		defer mu.Unlock()
		linea := map[string]string{"hora": time.Now().Format(time.RFC3339), "accion": accion, "objeto": objeto, "origen": origen}
		if err := json.NewEncoder(f).Encode(linea); err != nil {
			log.Print("auditoría: ", err)
		}
	}, nil
}

func main() {
	dir := entorno("CENTRAL_DATOS", "/datos")
	clave, err := os.ReadFile(entorno("CENTRAL_CLAVE", "/secretos/clave_central"))
	if err != nil || len(strings.TrimSpace(string(clave))) < 24 {
		log.Fatal("falta la clave de administración (24 caracteres o más)")
	}
	permitidas, err := redes(os.Getenv("CENTRAL_PERMITIDAS"))
	if err != nil {
		log.Fatal(err)
	}
	dias, err := strconv.Atoi(entorno("CENTRAL_CUARENTENA_DIAS", "31"))
	if err != nil || dias < 1 {
		log.Fatal("CENTRAL_CUARENTENA_DIAS no válido")
	}
	almacen, err := abrirAlmacen(dir)
	if err != nil {
		log.Fatal("estado: ", err)
	}
	auditar, err := auditoria(filepath.Join(dir, "auditoria.log"))
	if err != nil {
		log.Fatal(err)
	}
	c := &Central{
		almacen: almacen, claveAdmin: strings.TrimSpace(string(clave)), permitidas: permitidas,
		cuarentena: time.Duration(dias) * 24 * time.Hour, auditar: auditar, ahora: time.Now,
		rutaAuditoria: filepath.Join(dir, "auditoria.log"),
		http:          &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
	s := &http.Server{Addr: ":" + entorno("CENTRAL_PUERTO", "9440"), Handler: c.rutas(),
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	log.Print("central escuchando en ", s.Addr)
	log.Fatal(s.ListenAndServe())
}

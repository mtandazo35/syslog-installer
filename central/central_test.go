package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// nodoFalso imita la API de altas y vmauth de un servidor.
type nodoFalso struct {
	mu       sync.Mutex
	cuentas  map[int]string
	libre    uint64
	falla    bool // las altas responden 500
	s        *httptest.Server
	cabecera http.Header // de la última consulta
}

func nuevoNodo(t *testing.T) *nodoFalso {
	n := &nodoFalso{cuentas: map[int]string{}, libre: 90}
	n.s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		defer n.mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/select/") {
			u, k, _ := r.BasicAuth()
			var num int
			fmt.Sscanf(u, "c%d", &num)
			if k == "" || n.cuentas[num] != k {
				w.WriteHeader(401)
				return
			}
			n.cabecera = r.Header.Clone()
			fmt.Fprintf(w, `{"cuenta":%q,"ultimo":"2027-01-01T00:00:00Z"}`, u)
			return
		}
		if r.Header.Get("Authorization") != "Bearer altas" {
			w.WriteHeader(401)
			return
		}
		var num int
		fmt.Sscanf(r.URL.Path, "/cuentas/%d", &num)
		switch {
		case r.URL.Path == "/estado":
			lista := []int{}
			for k := range n.cuentas {
				lista = append(lista, k)
			}
			responder(w, 200, estadoNodo{PuertoInicial: 5201, CuentasMax: 3, Cuentas: lista, DiscoLibre: n.libre, DiscoTotal: 100})
		case r.Method == "PUT" && n.falla:
			w.WriteHeader(500)
		case r.Method == "PUT":
			var p struct{ Clave string }
			_ = json.NewDecoder(r.Body).Decode(&p)
			n.cuentas[num] = p.Clave
		case r.Method == "DELETE":
			delete(n.cuentas, num)
		}
	}))
	t.Cleanup(n.s.Close)
	return n
}

type prueba struct {
	t   *testing.T
	c   *Central
	h   http.Handler
	dir string
}

func nueva(t *testing.T) *prueba {
	dir := t.TempDir()
	a, err := abrirAlmacen(dir)
	if err != nil {
		t.Fatal(err)
	}
	p, err := redes("192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	c := &Central{almacen: a, claveAdmin: "admin", permitidas: p, cuarentena: 24 * time.Hour,
		auditar: func(_, _, _ string) {}, ahora: time.Now,
		rutaAuditoria: filepath.Join(dir, "auditoria.log"), http: &http.Client{Timeout: 2 * time.Second}}
	return &prueba{t, c, c.rutas(), dir}
}

func (p *prueba) pedir(metodo, ruta, cuerpo string, preparar ...func(*http.Request)) (int, map[string]any) {
	r := httptest.NewRequest(metodo, ruta, strings.NewReader(cuerpo)) // origen 192.0.2.1
	r.Header.Set("Authorization", "Bearer admin")
	for _, f := range preparar {
		f(r)
	}
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, r)
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	return w.Code, m
}

func (p *prueba) registrar(nombre string, n *nodoFalso) {
	cuerpo := fmt.Sprintf(`{"nombre":%q,"direccion":"%s.example","url_consulta":%q,"url_altas":%q,"clave_altas":"altas"}`, nombre, nombre, n.s.URL, n.s.URL)
	if c, m := p.pedir("POST", "/nodos", cuerpo); c != 201 {
		p.t.Fatal("alta de nodo", c, m)
	}
}

func (p *prueba) servicio(cuenta string) (id, clave, nodo string, puerto int) {
	c, m := p.pedir("POST", "/servicios", fmt.Sprintf(`{"cuenta":%q,"nombre":"syslog"}`, cuenta))
	if c != 201 {
		p.t.Fatal("alta de servicio", c, m)
	}
	s := m["servicio"].(map[string]any)
	return m["usuario"].(string), m["clave"].(string), s["nodo"].(string), int(s["puerto"].(float64))
}

func (p *prueba) consultar(id, clave string) (int, map[string]any) {
	return p.pedir("POST", "/select/logsql/query", "query=*", func(r *http.Request) {
		r.SetBasicAuth(id, clave)
		r.Header.Set("AccountID", "999")
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
}

func TestRepartoYConsultaAislada(t *testing.T) {
	p, a, b := nueva(t), nuevoNodo(t), nuevoNodo(t)
	p.registrar("a", a)
	p.registrar("b", b)
	id1, k1, n1, puerto := p.servicio("uno")
	id2, k2, n2, _ := p.servicio("dos")
	if n1 == n2 || puerto != 5201 {
		t.Fatal("no repartió entre los dos nodos:", n1, n2, puerto)
	}
	if c, m := p.consultar(id1, k1); c != 200 || m["cuenta"] != "c1" {
		t.Fatal("consulta", c, m)
	}
	for _, n := range []*nodoFalso{a, b} {
		if n.cabecera != nil && n.cabecera.Get("AccountID") != "" {
			t.Fatal("llegó al nodo una cabecera del cliente")
		}
	}
	if c, _ := p.consultar(id1, k2); c != 401 {
		t.Fatal("la llave de otro servicio sirvió:", c)
	}
	if c, _ := p.consultar(id2, k2); c != 200 {
		t.Fatal(c)
	}
	_, lista := p.pedir("GET", "/servicios?ultimo_log=1&cuenta=uno", "")
	l := lista["servicios"].([]any)
	if len(l) != 1 || l[0].(map[string]any)["ultimo_log"] == nil {
		t.Fatal("listado", lista)
	}
	guardado, err := os.ReadFile(filepath.Join(p.dir, "estado.json"))
	if err != nil || strings.Contains(string(guardado), k1) {
		t.Fatal("la llave del cliente quedó guardada", err)
	}
}

func TestRotarSuspenderActivarYPersistencia(t *testing.T) {
	p, a := nueva(t), nuevoNodo(t)
	p.registrar("a", a)
	id, vieja, _, _ := p.servicio("uno")
	_, m := p.pedir("POST", "/servicios/"+id+"/rotar", "")
	nuevaClave := m["clave"].(string)
	if c, _ := p.consultar(id, vieja); c != 401 {
		t.Fatal("la llave anterior sigue valiendo", c)
	}
	p.pedir("POST", "/servicios/"+id+"/suspender", "")
	if c, _ := p.consultar(id, nuevaClave); c != 403 {
		t.Fatal("suspendido consulta", c)
	}
	delete(a.cuentas, 1) // nodo reinstalado
	if c, m := p.pedir("POST", "/servicios/"+id+"/activar", ""); c != 200 {
		t.Fatal(c, m)
	}
	almacen, err := abrirAlmacen(p.dir) // reinicio de la central
	if err != nil {
		t.Fatal(err)
	}
	p.c.almacen = almacen
	if c, m := p.consultar(id, nuevaClave); c != 200 {
		t.Fatal("tras reiniciar", c, m)
	}
}

func TestBajaNoReutilizaElNumero(t *testing.T) {
	p, a := nueva(t), nuevoNodo(t)
	p.registrar("a", a)
	id, k, _, _ := p.servicio("uno")
	if c, m := p.pedir("DELETE", "/servicios/"+id, ""); c != 200 {
		t.Fatal(c, m)
	}
	if c, _ := p.consultar(id, k); c != 401 || len(a.cuentas) != 0 {
		t.Fatal("la baja dejó acceso", c, a.cuentas)
	}
	if _, _, _, puerto := p.servicio("dos"); puerto != 5202 {
		t.Fatal("reutilizó el número con registros del anterior:", puerto)
	}
	p.c.ahora = func() time.Time { return time.Now().Add(25 * time.Hour) }
	if _, _, _, puerto := p.servicio("tres"); puerto != 5201 {
		t.Fatal("pasada la cuarentena debía reutilizarse:", puerto)
	}
}

func TestBajaConNodoCaidoCortaElAcceso(t *testing.T) {
	p, a := nueva(t), nuevoNodo(t)
	p.registrar("a", a)
	id, k, _, _ := p.servicio("uno")
	a.s.Close()
	if c, _ := p.pedir("DELETE", "/servicios/"+id, ""); c != 502 {
		t.Fatal(c)
	}
	if c, _ := p.consultar(id, k); c != 403 {
		t.Fatal("sigue consultando", c)
	}
	if c, _ := p.pedir("POST", "/servicios/"+id+"/activar", ""); c != 409 {
		t.Fatal("se reactivó un servicio en baja", c)
	}
}

func TestNodosQueNoReciben(t *testing.T) {
	p, a, b := nueva(t), nuevoNodo(t), nuevoNodo(t)
	p.registrar("a", a)
	p.registrar("b", b)
	b.libre = 10 // disco casi lleno
	p.pedir("PATCH", "/nodos/a", `{"cerrado":true}`)
	if c, _ := p.pedir("POST", "/servicios", `{"cuenta":"uno","nombre":"syslog"}`); c != 503 {
		t.Fatal("debía rechazar", c)
	}
	p.pedir("PATCH", "/nodos/a", `{"cerrado":false}`)
	a.cuentas[1] = "creada-fuera-de-la-central"
	if _, _, nodo, puerto := p.servicio("uno"); nodo != "a" || puerto != 5202 {
		t.Fatal("pisó una cuenta ajena o usó el disco lleno:", nodo, puerto)
	}
	if c, _ := p.pedir("DELETE", "/nodos/a", ""); c != 409 {
		t.Fatal("borró un nodo con servicios", c)
	}
}

func TestAltaFallidaNoDejaServicio(t *testing.T) {
	p, a := nueva(t), nuevoNodo(t)
	p.registrar("a", a)
	a.falla = true
	if c, _ := p.pedir("POST", "/servicios", `{"cuenta":"uno","nombre":"syslog"}`); c != 502 {
		t.Fatal(c)
	}
	if _, m := p.pedir("GET", "/servicios", ""); len(m["servicios"].([]any)) != 0 {
		t.Fatal("quedó un servicio a medias", m)
	}
}

func TestAltasSimultaneasNoRepitenPuerto(t *testing.T) {
	p, a := nueva(t), nuevoNodo(t)
	p.registrar("a", a)
	var g sync.WaitGroup
	puertos := make(chan int, 3)
	for i := range 3 {
		g.Add(1)
		go func() {
			defer g.Done()
			_, _, _, puerto := p.servicio(fmt.Sprintf("c%d", i))
			puertos <- puerto
		}()
	}
	g.Wait()
	vistos := map[int]bool{}
	for range 3 {
		vistos[<-puertos] = true
	}
	if len(vistos) != 3 {
		t.Fatal("puertos repetidos", vistos)
	}
}

func TestAdministracionProtegida(t *testing.T) {
	p := nueva(t)
	if c, _ := p.pedir("GET", "/servicios", "", func(r *http.Request) { r.Header.Set("Authorization", "Bearer otra") }); c != 401 {
		t.Fatal(c)
	}
	if c, _ := p.pedir("GET", "/servicios", "", func(r *http.Request) { r.RemoteAddr = "198.51.100.9:1000" }); c != 403 {
		t.Fatal(c)
	}
	if _, err := redes("0.0.0.0/0"); err == nil {
		t.Fatal("aceptó todo el mundo")
	}
}

func TestEstadoIlegibleNoSePisa(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "estado.json"), []byte("{roto"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := abrirAlmacen(dir); err == nil {
		t.Fatal("abrió un estado roto")
	}
}

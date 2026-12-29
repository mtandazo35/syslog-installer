package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Un nodo con menos espacio libre que esto no recibe servicios nuevos.
const discoLibreMinimo = 0.25

var (
	nombreValido = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,63}$`)
	// Las mismas rutas de consulta que permite vmauth en cada nodo.
	rutasConsulta = []string{"query", "tail", "hits", "stats_query", "stats_query_range", "field_names", "field_values", "streams"}

	errSinSitio  = errors.New("no hay ningún servidor disponible")
	errNoExiste  = errors.New("no existe")
	errConflicto = errors.New("ya existe")
)

// Central atiende la API: nodos y servicios para la plataforma, consultas para cada servicio.
type Central struct {
	almacen    *Almacen
	claveAdmin string
	permitidas []netip.Prefix // desde dónde se administra
	cuarentena time.Duration  // cuánto tarda en reutilizarse un número
	auditar    func(accion, objeto, origen string)
	http       *http.Client
	ahora      func() time.Time
}

func (c *Central) rutas() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /salud", func(w http.ResponseWriter, _ *http.Request) { responder(w, 200, map[string]bool{"ok": true}) })
	m.HandleFunc("GET /nodos", c.admin(c.listarNodos))
	m.HandleFunc("POST /nodos", c.admin(c.crearNodo))
	m.HandleFunc("PATCH /nodos/{nombre}", c.admin(c.cambiarNodo))
	m.HandleFunc("DELETE /nodos/{nombre}", c.admin(c.borrarNodo))
	m.HandleFunc("GET /servicios", c.admin(c.listarServicios))
	m.HandleFunc("POST /servicios", c.admin(c.crearServicio))
	m.HandleFunc("POST /servicios/{id}/rotar", c.admin(c.rotar))
	m.HandleFunc("POST /servicios/{id}/suspender", c.admin(c.suspender))
	m.HandleFunc("POST /servicios/{id}/activar", c.admin(c.activar))
	m.HandleFunc("DELETE /servicios/{id}", c.admin(c.borrarServicio))
	for _, r := range rutasConsulta {
		m.HandleFunc("/select/logsql/"+r, c.consulta)
	}
	return m
}

func responder(w http.ResponseWriter, codigo int, cuerpo any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(codigo)
	_ = json.NewEncoder(w).Encode(cuerpo)
}

func fallar(w http.ResponseWriter, codigo int, mensaje string) {
	responder(w, codigo, map[string]string{"error": mensaje})
}

func origen(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func (c *Central) admin(f http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip, err := netip.ParseAddr(origen(r))
		dentro := false
		for _, p := range c.permitidas {
			dentro = dentro || (err == nil && p.Contains(ip.Unmap()))
		}
		if !dentro {
			fallar(w, 403, "origen no permitido")
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+c.claveAdmin)) != 1 {
			fallar(w, 401, "clave incorrecta")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		f(w, r)
	}
}

func leerCuerpo(w http.ResponseWriter, r *http.Request, destino any) bool {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(destino) != nil {
		fallar(w, 400, "cuerpo no válido")
		return false
	}
	return true
}

func aleatorio(bytes int) string {
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		panic(err) // sin azar no se emiten llaves
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func huella(clave string) string {
	h := sha256.Sum256([]byte(clave))
	return hex.EncodeToString(h[:])
}

// ---- llamadas al nodo ----

type estadoNodo struct {
	PuertoInicial int    `json:"puerto_inicial"`
	CuentasMax    int    `json:"cuentas_max"`
	Cuentas       []int  `json:"cuentas"`
	DiscoLibre    uint64 `json:"disco_libre"`
	DiscoTotal    uint64 `json:"disco_total"`
}

func (c *Central) alNodo(ctx context.Context, n Nodo, metodo, ruta string, cuerpo, destino any) error {
	var lector io.Reader
	if cuerpo != nil {
		b, err := json.Marshal(cuerpo)
		if err != nil {
			return err
		}
		lector = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, strings.TrimRight(n.URLAltas, "/")+ruta, lector)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+n.ClaveAltas)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("sin respuesta del servidor %s", n.Nombre)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("el servidor %s respondió %d", n.Nombre, resp.StatusCode)
	}
	if destino == nil {
		return nil
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(destino) != nil {
		return fmt.Errorf("respuesta no válida del servidor %s", n.Nombre)
	}
	return nil
}

func (c *Central) estadoDe(ctx context.Context, n Nodo) (estadoNodo, error) {
	var e estadoNodo
	ctx, cancelar := context.WithTimeout(ctx, 5*time.Second)
	defer cancelar()
	err := c.alNodo(ctx, n, "GET", "/estado", nil, &e)
	if err == nil && (e.CuentasMax < 1 || e.PuertoInicial < 1) {
		err = fmt.Errorf("respuesta no válida del servidor %s", n.Nombre)
	}
	return e, err
}

func (c *Central) crearCuenta(ctx context.Context, n Nodo, numero int, clave string) error {
	return c.alNodo(ctx, n, "PUT", fmt.Sprintf("/cuentas/%d", numero), map[string]string{"clave": clave}, nil)
}

// ---- nodos ----

func (c *Central) copiaNodos() []Nodo {
	var l []Nodo
	c.almacen.leer(func(d *Datos) {
		for _, n := range d.Nodos {
			l = append(l, *n)
		}
	})
	sort.Slice(l, func(i, j int) bool { return l[i].Nombre < l[j].Nombre })
	return l
}

type vistaNodo struct {
	Nombre     string  `json:"nombre"`
	Direccion  string  `json:"direccion"`
	Desde      int     `json:"desde"`
	Hasta      int     `json:"hasta"`
	Cerrado    bool    `json:"cerrado"`
	Responde   bool    `json:"responde"`
	Servicios  int     `json:"servicios"`
	DiscoLibre float64 `json:"disco_libre_porcentaje"`
}

func (c *Central) listarNodos(w http.ResponseWriter, r *http.Request) {
	nodos := c.copiaNodos()
	vistas := make([]vistaNodo, len(nodos))
	listo := make(chan struct{})
	for i, n := range nodos {
		go func() {
			defer func() { listo <- struct{}{} }()
			v := vistaNodo{Nombre: n.Nombre, Direccion: n.Direccion, Desde: n.Desde, Hasta: n.Hasta, Cerrado: n.Cerrado}
			if e, err := c.estadoDe(r.Context(), n); err == nil {
				v.Responde = true
				if e.DiscoTotal > 0 {
					v.DiscoLibre = float64(e.DiscoLibre*1000/e.DiscoTotal) / 10
				}
			}
			c.almacen.leer(func(d *Datos) {
				for _, s := range d.Servicios {
					if s.Nodo == n.Nombre {
						v.Servicios++
					}
				}
			})
			vistas[i] = v
		}()
	}
	for range nodos {
		<-listo
	}
	responder(w, 200, map[string]any{"nodos": vistas})
}

func urlValida(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil && u.RawQuery == ""
}

func (c *Central) crearNodo(w http.ResponseWriter, r *http.Request) {
	var n Nodo
	if !leerCuerpo(w, r, &n) {
		return
	}
	if !nombreValido.MatchString(n.Nombre) || !nombreValido.MatchString(n.Direccion) ||
		!urlValida(n.URLConsulta) || !urlValida(n.URLAltas) || n.ClaveAltas == "" {
		fallar(w, 400, "faltan o sobran datos: nombre, direccion, url_consulta, url_altas, clave_altas")
		return
	}
	e, err := c.estadoDe(r.Context(), n) // comprueba dirección, clave y permiso antes de registrar
	if err != nil {
		fallar(w, 502, err.Error())
		return
	}
	if n.Desde == 0 {
		n.Desde = 1
	}
	if n.Hasta == 0 {
		n.Hasta = e.CuentasMax
	}
	if n.Desde < 1 || n.Hasta > e.CuentasMax || n.Desde > n.Hasta {
		fallar(w, 400, fmt.Sprintf("rango no válido: el servidor admite de 1 a %d", e.CuentasMax))
		return
	}
	err = c.almacen.cambiar(func(d *Datos) error {
		if _, hay := d.Nodos[n.Nombre]; hay {
			return errConflicto
		}
		d.Nodos[n.Nombre] = &n
		return nil
	})
	if c.falloAlmacen(w, err) {
		return
	}
	c.auditar("nodo_alta", n.Nombre, origen(r))
	responder(w, 201, map[string]any{"nombre": n.Nombre, "desde": n.Desde, "hasta": n.Hasta})
}

func (c *Central) cambiarNodo(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Cerrado *bool `json:"cerrado"`
	}
	if !leerCuerpo(w, r, &p) {
		return
	}
	if p.Cerrado == nil {
		fallar(w, 400, "falta «cerrado»")
		return
	}
	nombre := r.PathValue("nombre")
	err := c.almacen.cambiar(func(d *Datos) error {
		n, hay := d.Nodos[nombre]
		if !hay {
			return errNoExiste
		}
		n.Cerrado = *p.Cerrado
		return nil
	})
	if c.falloAlmacen(w, err) {
		return
	}
	c.auditar(fmt.Sprintf("nodo_cerrado=%t", *p.Cerrado), nombre, origen(r))
	responder(w, 200, map[string]bool{"ok": true})
}

func (c *Central) borrarNodo(w http.ResponseWriter, r *http.Request) {
	nombre := r.PathValue("nombre")
	err := c.almacen.cambiar(func(d *Datos) error {
		if _, hay := d.Nodos[nombre]; !hay {
			return errNoExiste
		}
		for _, s := range d.Servicios {
			if s.Nodo == nombre {
				return errors.New("el servidor todavía tiene servicios")
			}
		}
		delete(d.Nodos, nombre) // sus reservas se conservan por si se vuelve a registrar
		return nil
	})
	if c.falloAlmacen(w, err) {
		return
	}
	c.auditar("nodo_baja", nombre, origen(r))
	responder(w, 200, map[string]bool{"ok": true})
}

func (c *Central) falloAlmacen(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, errNoExiste):
		fallar(w, 404, err.Error())
	case errors.Is(err, errSinSitio):
		fallar(w, 503, err.Error())
	default:
		fallar(w, 409, err.Error())
	}
	return true
}

// ---- servicios ----

type vistaServicio struct {
	ID        string    `json:"id"`
	Cuenta    string    `json:"cuenta"`
	Nombre    string    `json:"nombre"`
	Estado    string    `json:"estado"`
	Nodo      string    `json:"nodo"`
	Direccion string    `json:"direccion"`
	Puerto    int       `json:"puerto"`
	Creado    time.Time `json:"creado"`
	UltimoLog string    `json:"ultimo_log,omitempty"`
}

func vista(d *Datos, s *Servicio) vistaServicio {
	v := vistaServicio{ID: s.ID, Cuenta: s.Cuenta, Nombre: s.Nombre, Estado: s.Estado, Nodo: s.Nodo, Puerto: s.Puerto, Creado: s.Creado}
	if n := d.Nodos[s.Nodo]; n != nil {
		v.Direccion = n.Direccion
	}
	return v
}

// ultimoLog pregunta al nodo la hora del último registro; vacío si no hay o no responde.
func (c *Central) ultimoLog(ctx context.Context, n Nodo, s Servicio) string {
	ctx, cancelar := context.WithTimeout(ctx, 3*time.Second)
	defer cancelar()
	form := url.Values{"query": {"* | stats max(_time) ultimo"}}
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(n.URLConsulta, "/")+"/select/logsql/query", strings.NewReader(form.Encode()))
	if err != nil {
		return ""
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(fmt.Sprintf("c%d", s.Numero), s.ClaveNodo)
	resp, err := c.http.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var fila struct {
		Ultimo string `json:"ultimo"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&fila) != nil {
		return ""
	}
	return fila.Ultimo
}

// listarServicios acepta ?cuenta= y, con ?ultimo_log=1, consulta a cada nodo.
func (c *Central) listarServicios(w http.ResponseWriter, r *http.Request) {
	cuenta := r.URL.Query().Get("cuenta")
	lista := []vistaServicio{}
	var copias []Servicio
	nodos := map[string]Nodo{}
	c.almacen.leer(func(d *Datos) {
		for _, s := range d.Servicios {
			if cuenta == "" || s.Cuenta == cuenta {
				lista = append(lista, vista(d, s))
				copias = append(copias, *s)
			}
		}
		for k, n := range d.Nodos {
			nodos[k] = *n
		}
	})
	if r.URL.Query().Get("ultimo_log") == "1" {
		turnos, listo := make(chan struct{}, 8), make(chan struct{})
		for i := range copias {
			go func() {
				turnos <- struct{}{}
				lista[i].UltimoLog = c.ultimoLog(r.Context(), nodos[copias[i].Nodo], copias[i])
				<-turnos
				listo <- struct{}{}
			}()
		}
		for range copias {
			<-listo
		}
	}
	sort.Slice(lista, func(i, j int) bool { return lista[i].Creado.Before(lista[j].Creado) })
	responder(w, 200, map[string]any{"servicios": lista})
}

type candidato struct {
	nodo   Nodo
	estado estadoNodo
}

// reservar elige el nodo abierto con menos servicios (a igualdad, más disco libre) y aparta un número.
func (c *Central) reservar(candidatos []candidato, s *Servicio) (Nodo, error) {
	var elegido Nodo
	err := c.almacen.cambiar(func(d *Datos) error {
		ahora := c.ahora()
		vigentes := d.Reservas[:0]
		for _, r := range d.Reservas {
			if r.Hasta.After(ahora) {
				vigentes = append(vigentes, r)
			}
		}
		d.Reservas = vigentes

		mejorCarga, mejorLibre := -1, 0.0
		for _, k := range candidatos {
			n := d.Nodos[k.nodo.Nombre]
			if n == nil || n.Cerrado {
				continue
			}
			libre := 0.0
			if k.estado.DiscoTotal > 0 {
				libre = float64(k.estado.DiscoLibre) / float64(k.estado.DiscoTotal)
			}
			if libre < discoLibreMinimo {
				continue
			}
			ocupados, carga := map[int]bool{}, 0
			for _, x := range k.estado.Cuentas {
				ocupados[x] = true // incluye cuentas creadas fuera de la central
			}
			for _, x := range d.Servicios {
				if x.Nodo == n.Nombre {
					ocupados[x.Numero] = true
					carga++
				}
			}
			for _, x := range d.Reservas {
				if x.Nodo == n.Nombre {
					ocupados[x.Numero] = true
				}
			}
			numero := 0
			for i := n.Desde; i <= n.Hasta && i <= k.estado.CuentasMax; i++ {
				if !ocupados[i] {
					numero = i
					break
				}
			}
			if numero == 0 {
				continue
			}
			if mejorCarga < 0 || carga < mejorCarga || (carga == mejorCarga && libre > mejorLibre) {
				mejorCarga, mejorLibre, elegido = carga, libre, *n
				s.Nodo, s.Numero, s.Puerto = n.Nombre, numero, k.estado.PuertoInicial+numero-1
			}
		}
		if mejorCarga < 0 {
			return errSinSitio
		}
		d.Servicios[s.ID] = s
		return nil
	})
	return elegido, err
}

func (c *Central) crearServicio(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Cuenta string `json:"cuenta"`
		Nombre string `json:"nombre"`
	}
	if !leerCuerpo(w, r, &p) {
		return
	}
	if !nombreValido.MatchString(p.Cuenta) || !nombreValido.MatchString(p.Nombre) {
		fallar(w, 400, "cuenta y nombre: de 1 a 64 letras, números, espacio, punto, - o _")
		return
	}
	var candidatos []candidato
	for _, n := range c.copiaNodos() {
		if n.Cerrado {
			continue
		}
		if e, err := c.estadoDe(r.Context(), n); err == nil {
			candidatos = append(candidatos, candidato{n, e})
		} else {
			log.Print(err)
		}
	}
	clave := aleatorio(32)
	s := &Servicio{ID: "s" + strings.ToLower(hex.EncodeToString([]byte(aleatorio(6)))), Cuenta: p.Cuenta, Nombre: p.Nombre,
		HashClave: huella(clave), ClaveNodo: aleatorio(32), Estado: pendiente, Creado: c.ahora().UTC()}
	nodo, err := c.reservar(candidatos, s)
	if c.falloAlmacen(w, err) {
		return
	}
	if err := c.crearCuenta(r.Context(), nodo, s.Numero, s.ClaveNodo); err != nil {
		// El nodo pudo llegar a crearla: se intenta quitar y el número queda reservado.
		ctx, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelar()
		_ = c.alNodo(ctx, nodo, "DELETE", fmt.Sprintf("/cuentas/%d", s.Numero), nil, nil)
		if e := c.liberar(s.ID); e != nil {
			log.Print("no se pudo liberar ", s.ID, ": ", e)
		}
		fallar(w, 502, err.Error())
		return
	}
	var v vistaServicio
	err = c.almacen.cambiar(func(d *Datos) error {
		x := d.Servicios[s.ID]
		if x == nil {
			return errNoExiste
		}
		x.Estado = activo
		v = vista(d, x)
		return nil
	})
	if c.falloAlmacen(w, err) {
		return
	}
	c.auditar("servicio_alta", s.ID+" cuenta="+s.Cuenta+" nodo="+s.Nodo, origen(r))
	responder(w, 201, map[string]any{"servicio": v, "usuario": s.ID, "clave": clave})
}

// liberar quita el servicio y aparta su número durante la cuarentena.
func (c *Central) liberar(id string) error {
	return c.almacen.cambiar(func(d *Datos) error {
		s := d.Servicios[id]
		if s == nil {
			return errNoExiste
		}
		d.Reservas = append(d.Reservas, Reserva{Nodo: s.Nodo, Numero: s.Numero, Hasta: c.ahora().Add(c.cuarentena)})
		delete(d.Servicios, id)
		return nil
	})
}

// modificar aplica f a un servicio que no esté de baja ni a medio crear.
func (c *Central) modificar(w http.ResponseWriter, r *http.Request, accion string, f func(*Servicio)) bool {
	id := r.PathValue("id")
	err := c.almacen.cambiar(func(d *Datos) error {
		s := d.Servicios[id]
		if s == nil {
			return errNoExiste
		}
		if s.Estado != activo && s.Estado != suspendido {
			return errors.New("el servicio está " + s.Estado + ": solo se puede eliminar")
		}
		f(s)
		return nil
	})
	if c.falloAlmacen(w, err) {
		return false
	}
	c.auditar(accion, id, origen(r))
	return true
}

func (c *Central) rotar(w http.ResponseWriter, r *http.Request) {
	clave := aleatorio(32)
	if c.modificar(w, r, "servicio_rotar", func(s *Servicio) { s.HashClave = huella(clave) }) {
		responder(w, 200, map[string]any{"usuario": r.PathValue("id"), "clave": clave})
	}
}

func (c *Central) suspender(w http.ResponseWriter, r *http.Request) {
	if c.modificar(w, r, "servicio_suspender", func(s *Servicio) { s.Estado = suspendido }) {
		responder(w, 200, map[string]bool{"ok": true})
	}
}

// activar además vuelve a crear la cuenta en el nodo, por si este se reinstaló.
func (c *Central) activar(w http.ResponseWriter, r *http.Request) {
	var s Servicio
	var n Nodo
	c.almacen.leer(func(d *Datos) {
		if x := d.Servicios[r.PathValue("id")]; x != nil {
			s = *x
			if y := d.Nodos[x.Nodo]; y != nil {
				n = *y
			}
		}
	})
	if s.Estado == activo || s.Estado == suspendido {
		if err := c.crearCuenta(r.Context(), n, s.Numero, s.ClaveNodo); err != nil {
			fallar(w, 502, err.Error())
			return
		}
	}
	if c.modificar(w, r, "servicio_activar", func(x *Servicio) { x.Estado = activo }) {
		responder(w, 200, map[string]bool{"ok": true})
	}
}

// borrarServicio corta el acceso primero; si el nodo no responde se puede repetir.
func (c *Central) borrarServicio(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var s Servicio
	var n Nodo
	err := c.almacen.cambiar(func(d *Datos) error {
		x := d.Servicios[id]
		if x == nil {
			return errNoExiste
		}
		x.Estado = enBaja
		s = *x
		if y := d.Nodos[x.Nodo]; y != nil {
			n = *y
		}
		return nil
	})
	if c.falloAlmacen(w, err) {
		return
	}
	if err := c.alNodo(r.Context(), n, "DELETE", fmt.Sprintf("/cuentas/%d", s.Numero), nil, nil); err != nil {
		fallar(w, 502, "acceso cortado, pero falta la baja en el servidor: "+err.Error())
		return
	}
	if c.falloAlmacen(w, c.liberar(id)) {
		return
	}
	c.auditar("servicio_baja", id, origen(r))
	responder(w, 200, map[string]bool{"ok": true})
}

// ---- consultas ----

// consulta reenvía la petición al nodo del servicio. El inquilino lo fija el nodo según la cuenta.
func (c *Central) consulta(w http.ResponseWriter, r *http.Request) {
	usuario, clave, ok := r.BasicAuth()
	var s Servicio
	var n Nodo
	c.almacen.leer(func(d *Datos) {
		if x := d.Servicios[usuario]; x != nil {
			s = *x
			if y := d.Nodos[x.Nodo]; y != nil {
				n = *y
			}
		}
	})
	if !ok || s.ID == "" || subtle.ConstantTimeCompare([]byte(huella(clave)), []byte(s.HashClave)) != 1 {
		w.Header().Set("WWW-Authenticate", `Basic realm="syslog"`)
		fallar(w, 401, "usuario o clave incorrectos")
		return
	}
	if s.Estado != activo {
		fallar(w, 403, "servicio "+s.Estado)
		return
	}
	destino, err := url.Parse(n.URLConsulta)
	if err != nil || destino.Host == "" {
		fallar(w, 502, "servidor sin dirección")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	proxy := &httputil.ReverseProxy{
		FlushInterval: -1, // «tail» entrega según llega
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(destino)
			// Solo pasa lo necesario: nada de cabeceras del cliente que elijan inquilino.
			cabeceras := http.Header{}
			for _, k := range []string{"Content-Type", "Accept", "Accept-Encoding"} {
				if v := p.In.Header.Get(k); v != "" {
					cabeceras.Set(k, v)
				}
			}
			p.Out.Header = cabeceras
			p.Out.SetBasicAuth(fmt.Sprintf("c%d", s.Numero), s.ClaveNodo)
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			log.Print("consulta a ", n.Nombre, ": ", err)
			fallar(w, 502, "el servidor de registros no responde")
		},
	}
	proxy.ServeHTTP(w, r)
}

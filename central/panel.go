package main

// Panel web de la central: usuarios, sesiones y los archivos de la pantalla.

import (
	"bufio"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

//go:embed web
var archivosWeb embed.FS

const (
	cookieSesion   = "sesion"
	duracionSesion = 8 * time.Hour
	iteraciones    = 600_000
	claveMinima    = 12
	maxFallos      = 5
	bloqueo        = time.Minute
)

var usuarioValido = regexp.MustCompile(`^[A-Za-z0-9._-]{3,32}$`)

// Usuario entra al panel. La contraseña no se guarda.
type Usuario struct {
	Sal  string `json:"sal"`
	Hash string `json:"hash"`
}

type sesion struct {
	usuario string
	caduca  time.Time
}

type intentos struct {
	fallos int
	hasta  time.Time
}

// sesiones vive en memoria: al reiniciar la central hay que volver a entrar.
type sesiones struct {
	mu       sync.Mutex
	abiertas map[string]sesion
	fallos   map[string]intentos
}

func derivar(clave string, sal []byte) string {
	h, err := pbkdf2.Key(sha256.New, clave, sal, iteraciones, 32)
	if err != nil {
		panic(err)
	}
	return base64.RawStdEncoding.EncodeToString(h)
}

func nuevoUsuario(clave string) *Usuario {
	sal := make([]byte, 16)
	if _, err := rand.Read(sal); err != nil {
		panic(err)
	}
	return &Usuario{Sal: base64.RawStdEncoding.EncodeToString(sal), Hash: derivar(clave, sal)}
}

func (u *Usuario) coincide(clave string) bool {
	sal, err := base64.RawStdEncoding.DecodeString(u.Sal)
	return err == nil && subtle.ConstantTimeCompare([]byte(derivar(clave, sal)), []byte(u.Hash)) == 1
}

// enSesion devuelve el usuario de la cookie. Exige la cabecera X-Panel, que otra web no puede enviar.
func (c *Central) enSesion(r *http.Request) (string, bool) {
	k, err := r.Cookie(cookieSesion)
	if err != nil || r.Header.Get("X-Panel") != "1" {
		return "", false
	}
	c.web.mu.Lock()
	defer c.web.mu.Unlock()
	s, hay := c.web.abiertas[huella(k.Value)]
	if !hay || c.ahora().After(s.caduca) {
		return "", false
	}
	return s.usuario, true
}

func (c *Central) abrirSesion(w http.ResponseWriter, r *http.Request, usuario string) {
	valor := aleatorio(32)
	c.web.mu.Lock()
	if c.web.abiertas == nil {
		c.web.abiertas = map[string]sesion{}
	}
	for k, s := range c.web.abiertas {
		if c.ahora().After(s.caduca) {
			delete(c.web.abiertas, k)
		}
	}
	c.web.abiertas[huella(valor)] = sesion{usuario, c.ahora().Add(duracionSesion)}
	c.web.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: cookieSesion, Value: valor, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: int(duracionSesion.Seconds()),
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"})
}

// cerrarSesiones cierra las de un usuario, por ejemplo al cambiar su contraseña.
func (c *Central) cerrarSesiones(usuario string) {
	c.web.mu.Lock()
	defer c.web.mu.Unlock()
	for k, s := range c.web.abiertas {
		if s.usuario == usuario {
			delete(c.web.abiertas, k)
		}
	}
}

func (c *Central) bloqueado(ip string) bool {
	c.web.mu.Lock()
	defer c.web.mu.Unlock()
	i := c.web.fallos[ip]
	return i.fallos >= maxFallos && c.ahora().Before(i.hasta)
}

func (c *Central) anotarIntento(ip string, bien bool) {
	c.web.mu.Lock()
	defer c.web.mu.Unlock()
	if c.web.fallos == nil {
		c.web.fallos = map[string]intentos{}
	}
	if bien {
		delete(c.web.fallos, ip)
		return
	}
	i := c.web.fallos[ip]
	if c.ahora().After(i.hasta) {
		i.fallos = 0
	}
	i.fallos++
	i.hasta = c.ahora().Add(bloqueo)
	c.web.fallos[ip] = i
}

type credenciales struct {
	Usuario string `json:"usuario"`
	Clave   string `json:"clave"`
}

// publica protege las rutas de entrada: solo IP permitidas y peticiones hechas por la propia pantalla.
func (c *Central) publica(f http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !c.ipPermitida(r) {
			fallar(w, 403, "origen no permitido")
			return
		}
		if r.Method != http.MethodGet && r.Header.Get("X-Panel") != "1" {
			fallar(w, 403, "petición no válida")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		f(w, r)
	}
}

func (c *Central) verSesion(w http.ResponseWriter, r *http.Request) {
	configurado := false
	c.almacen.leer(func(d *Datos) { configurado = len(d.Usuarios) > 0 })
	usuario, _ := c.enSesion(r)
	responder(w, 200, map[string]any{"configurado": configurado, "usuario": usuario})
}

// primerUsuario solo sirve mientras no exista ninguno.
func (c *Central) primerUsuario(w http.ResponseWriter, r *http.Request) {
	var p credenciales
	if !leerCuerpo(w, r, &p) {
		return
	}
	if !usuarioValido.MatchString(p.Usuario) || len(p.Clave) < claveMinima {
		fallar(w, 400, "Usuario de 3 a 32 letras o números y contraseña de 12 caracteres o más")
		return
	}
	u := nuevoUsuario(p.Clave)
	err := c.almacen.cambiar(func(d *Datos) error {
		if len(d.Usuarios) > 0 {
			return errConflicto
		}
		d.Usuarios[p.Usuario] = u
		return nil
	})
	if c.falloAlmacen(w, err) {
		return
	}
	c.auditar("usuario_alta", p.Usuario, origen(r))
	c.abrirSesion(w, r, p.Usuario)
	responder(w, 201, map[string]string{"usuario": p.Usuario})
}

func (c *Central) entrar(w http.ResponseWriter, r *http.Request) {
	var p credenciales
	if !leerCuerpo(w, r, &p) {
		return
	}
	ip := origen(r)
	if c.bloqueado(ip) {
		fallar(w, 429, "Demasiados intentos. Espere un minuto")
		return
	}
	var u Usuario
	c.almacen.leer(func(d *Datos) {
		if x := d.Usuarios[p.Usuario]; x != nil {
			u = *x
		}
	})
	bien := u.coincide(p.Clave) && u.Hash != ""
	c.anotarIntento(ip, bien)
	if !bien {
		c.auditar("acceso_fallido", p.Usuario, ip)
		fallar(w, 401, "Usuario o contraseña incorrectos")
		return
	}
	c.abrirSesion(w, r, p.Usuario)
	responder(w, 200, map[string]string{"usuario": p.Usuario})
}

func (c *Central) salir(w http.ResponseWriter, r *http.Request) {
	if k, err := r.Cookie(cookieSesion); err == nil {
		c.web.mu.Lock()
		delete(c.web.abiertas, huella(k.Value))
		c.web.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: cookieSesion, Path: "/", MaxAge: -1})
	responder(w, 200, map[string]bool{"ok": true})
}

func (c *Central) cambiarClave(w http.ResponseWriter, r *http.Request) {
	usuario, ok := c.enSesion(r)
	if !ok {
		fallar(w, 401, "Vuelva a entrar")
		return
	}
	var p struct {
		Actual string `json:"actual"`
		Nueva  string `json:"nueva"`
	}
	if !leerCuerpo(w, r, &p) {
		return
	}
	var u Usuario
	c.almacen.leer(func(d *Datos) {
		if x := d.Usuarios[usuario]; x != nil {
			u = *x
		}
	})
	if len(p.Nueva) < claveMinima || !u.coincide(p.Actual) {
		fallar(w, 400, "La contraseña actual no coincide o la nueva tiene menos de 12 caracteres")
		return
	}
	nuevo := nuevoUsuario(p.Nueva)
	err := c.almacen.cambiar(func(d *Datos) error { d.Usuarios[usuario] = nuevo; return nil })
	if c.falloAlmacen(w, err) {
		return
	}
	c.auditar("usuario_clave", usuario, origen(r))
	c.cerrarSesiones(usuario)
	c.abrirSesion(w, r, usuario)
	responder(w, 200, map[string]bool{"ok": true})
}

// historial devuelve las últimas 200 anotaciones, la más reciente primero.
func (c *Central) historial(w http.ResponseWriter, _ *http.Request) {
	lineas := []map[string]string{}
	if f, err := os.Open(c.rutaAuditoria); err == nil {
		defer f.Close()
		if fin, err := f.Seek(0, io.SeekEnd); err == nil {
			_, _ = f.Seek(max(0, fin-128*1024), io.SeekStart)
		}
		e := bufio.NewScanner(f)
		for e.Scan() {
			var l map[string]string
			if json.Unmarshal(e.Bytes(), &l) == nil {
				lineas = append(lineas, l)
			}
		}
	}
	if len(lineas) > 200 {
		lineas = lineas[len(lineas)-200:]
	}
	for i, j := 0, len(lineas)-1; i < j; i, j = i+1, j-1 {
		lineas[i], lineas[j] = lineas[j], lineas[i]
	}
	responder(w, 200, map[string]any{"historial": lineas})
}

func (c *Central) rutasPanel(m *http.ServeMux) {
	raiz, err := fs.Sub(archivosWeb, "web")
	if err != nil {
		panic(err)
	}
	estaticos := http.FileServerFS(raiz)
	pagina := func(w http.ResponseWriter, r *http.Request) {
		if !c.ipPermitida(r) {
			http.Error(w, "origen no permitido: "+strings.ReplaceAll(origen(r), "\n", ""), 403)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-cache")
		estaticos.ServeHTTP(w, r)
	}
	for _, ruta := range []string{"GET /{$}", "GET /app.js", "GET /estilo.css"} {
		m.HandleFunc(ruta, pagina)
	}
	m.HandleFunc("GET /sesion", c.publica(c.verSesion))
	m.HandleFunc("POST /sesion", c.publica(c.entrar))
	m.HandleFunc("POST /sesion/primera", c.publica(c.primerUsuario))
	m.HandleFunc("POST /sesion/clave", c.publica(c.cambiarClave))
	m.HandleFunc("DELETE /sesion", c.publica(c.salir))
	m.HandleFunc("GET /auditoria", c.maestra(c.historial))
}

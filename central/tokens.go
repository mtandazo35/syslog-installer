package main

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"time"
)

type claveActor struct{}

const (
	conServicios = "servicios"
	soloLectura  = "lectura"
)

// quien identifica en la auditoría desde dónde y con qué credencial se hizo algo.
func quien(r *http.Request) string {
	if actor, ok := r.Context().Value(claveActor{}).(string); ok {
		return origen(r) + " " + actor
	}
	return origen(r)
}

func (c *Central) ipPermitida(r *http.Request) bool {
	ip, err := netip.ParseAddr(origen(r))
	if err != nil {
		return false
	}
	for _, p := range c.permitidas {
		if p.Contains(ip.Unmap()) {
			return true
		}
	}
	return false
}

func (c *Central) esMaestra(credencial string) bool {
	return subtle.ConstantTimeCompare([]byte(credencial), []byte(c.claveAdmin)) == 1
}

// usarToken devuelve el nombre del token vigente y anota su uso (como mucho una vez por hora).
func (c *Central) usarToken(credencial string) (string, string, bool) {
	h, ahora := huella(credencial), c.ahora().UTC()
	nombre, permiso, id, anotar := "", "", "", false
	c.almacen.leer(func(d *Datos) {
		for _, t := range d.Tokens {
			if subtle.ConstantTimeCompare([]byte(h), []byte(t.Hash)) == 1 && (t.Caduca == nil || ahora.Before(*t.Caduca)) {
				nombre, permiso, id = t.Nombre, t.Permiso, t.ID
				anotar = t.UltimoUso == nil || ahora.Sub(*t.UltimoUso) > time.Hour
			}
		}
	})
	if anotar {
		_ = c.almacen.cambiar(func(d *Datos) error {
			if t := d.Tokens[id]; t != nil {
				t.UltimoUso = &ahora
			}
			return nil
		})
	}
	return nombre, permiso, id != ""
}

// protegida exige IP permitida y la clave maestra o, si conToken, un token vigente.
func (c *Central) protegida(conToken bool, f http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !c.ipPermitida(r) {
			fallar(w, 403, "origen no permitido")
			return
		}
		actor := "maestra"
		credencial, hay := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if usuario, ok := c.enSesion(r); ok {
			actor = "usuario:" + usuario
		} else if !hay || !c.esMaestra(credencial) {
			nombre, permiso, vale := "", "", false
			if hay {
				nombre, permiso, vale = c.usarToken(credencial)
			}
			if !vale {
				fallar(w, 401, "clave incorrecta")
				return
			}
			if !conToken {
				fallar(w, 403, "esta operación exige la clave maestra")
				return
			}
			if permiso == soloLectura && r.Method != http.MethodGet {
				fallar(w, 403, "este token es de solo lectura")
				return
			}
			actor = "token:" + nombre
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		f(w, r.WithContext(context.WithValue(r.Context(), claveActor{}, actor)))
	}
}

// admin admite token: lo que necesita un sistema que consume.
func (c *Central) admin(f http.HandlerFunc) http.HandlerFunc { return c.protegida(true, f) }

// maestra administra la propia central: servidores y tokens.
func (c *Central) maestra(f http.HandlerFunc) http.HandlerFunc { return c.protegida(false, f) }

func (c *Central) crearToken(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Nombre  string `json:"nombre"`
		Permiso string `json:"permiso"`
		Dias    int    `json:"dias"` // 0 = no caduca
	}
	if !leerCuerpo(w, r, &p) {
		return
	}
	if p.Permiso == "" {
		p.Permiso = conServicios
	}
	if !nombreValido.MatchString(p.Nombre) || p.Dias < 0 || p.Dias > 3650 || (p.Permiso != conServicios && p.Permiso != soloLectura) {
		fallar(w, 400, "nombre de 1 a 64 caracteres y, opcional, dias de 1 a 3650")
		return
	}
	valor := "sct_" + aleatorio(32)
	t := &Token{ID: "t" + hex.EncodeToString([]byte(aleatorio(6))), Nombre: p.Nombre, Permiso: p.Permiso, Hash: huella(valor), Creado: c.ahora().UTC()}
	if p.Dias > 0 {
		fin := t.Creado.Add(time.Duration(p.Dias) * 24 * time.Hour)
		t.Caduca = &fin
	}
	err := c.almacen.cambiar(func(d *Datos) error {
		for _, x := range d.Tokens {
			if x.Nombre == t.Nombre {
				return errConflicto
			}
		}
		d.Tokens[t.ID] = t
		return nil
	})
	if c.falloAlmacen(w, err) {
		return
	}
	c.auditar("token_alta", t.ID+" "+t.Nombre, quien(r))
	responder(w, 201, map[string]any{"id": t.ID, "nombre": t.Nombre, "caduca": t.Caduca, "token": valor})
}

func (c *Central) listarTokens(w http.ResponseWriter, _ *http.Request) {
	lista := []Token{}
	c.almacen.leer(func(d *Datos) {
		for _, t := range d.Tokens {
			copia := *t
			copia.Hash = ""
			lista = append(lista, copia)
		}
	})
	sort.Slice(lista, func(i, j int) bool { return lista[i].Creado.Before(lista[j].Creado) })
	responder(w, 200, map[string]any{"tokens": lista})
}

// rotarToken cambia el valor y conserva nombre, permiso y caducidad.
func (c *Central) rotarToken(w http.ResponseWriter, r *http.Request) {
	id, valor := r.PathValue("id"), "sct_"+aleatorio(32)
	err := c.almacen.cambiar(func(d *Datos) error {
		t := d.Tokens[id]
		if t == nil {
			return errNoExiste
		}
		t.Hash, t.UltimoUso = huella(valor), nil
		return nil
	})
	if c.falloAlmacen(w, err) {
		return
	}
	c.auditar("token_rotado", id, quien(r))
	responder(w, 200, map[string]string{"id": id, "token": valor})
}

func (c *Central) revocarToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := c.almacen.cambiar(func(d *Datos) error {
		if d.Tokens[id] == nil {
			return errNoExiste
		}
		delete(d.Tokens, id)
		return nil
	})
	if c.falloAlmacen(w, err) {
		return
	}
	c.auditar("token_revocado", id, quien(r))
	responder(w, 200, map[string]bool{"ok": true})
}

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// navegador guarda la cookie como lo haría la pantalla (origen 192.0.2.1).
type navegador struct {
	p      *prueba
	cookie *http.Cookie
}

func (n *navegador) pedir(metodo, ruta, cuerpo string, sinCabecera ...bool) (int, map[string]any) {
	r := httptest.NewRequest(metodo, ruta, strings.NewReader(cuerpo))
	if len(sinCabecera) == 0 {
		r.Header.Set("X-Panel", "1")
	}
	if n.cookie != nil {
		r.AddCookie(n.cookie)
	}
	w := httptest.NewRecorder()
	n.p.h.ServeHTTP(w, r)
	if k := w.Result().Cookies(); len(k) > 0 {
		n.cookie = k[0]
		if k[0].MaxAge >= 0 && (!k[0].HttpOnly || k[0].SameSite != http.SameSiteStrictMode) {
			n.p.t.Fatal("cookie sin protección")
		}
	}
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	return w.Code, m
}

func TestPrimerUsuarioEntrarYSalir(t *testing.T) {
	p := nueva(t)
	n := &navegador{p: p}
	if _, m := n.pedir("GET", "/sesion", ""); m["configurado"] != false {
		t.Fatal(m)
	}
	if c, _ := n.pedir("POST", "/sesion/primera", `{"usuario":"admin","clave":"corta"}`); c != 400 {
		t.Fatal("aceptó una contraseña corta", c)
	}
	if c, m := n.pedir("POST", "/sesion/primera", `{"usuario":"admin","clave":"una-clave-larga"}`); c != 201 {
		t.Fatal(c, m)
	}
	otro := &navegador{p: p}
	if c, _ := otro.pedir("POST", "/sesion/primera", `{"usuario":"intruso","clave":"una-clave-larga"}`); c != 409 {
		t.Fatal("se pudo crear un segundo primer usuario", c)
	}
	if c, _ := n.pedir("GET", "/tokens", ""); c != 200 {
		t.Fatal("la sesión no administra", c)
	}
	if c, _ := n.pedir("GET", "/tokens", "", true); c != 401 {
		t.Fatal("la cookie sola bastó: otra web podría usarla", c)
	}
	n.pedir("DELETE", "/sesion", "")
	if c, _ := n.pedir("GET", "/tokens", ""); c != 401 {
		t.Fatal("sigue dentro tras salir", c)
	}
	if c, _ := n.pedir("POST", "/sesion", `{"usuario":"admin","clave":"una-clave-larga"}`); c != 200 {
		t.Fatal(c)
	}
}

func TestAccesoSeBloqueaYCambioDeClave(t *testing.T) {
	p := nueva(t)
	n, otro := &navegador{p: p}, &navegador{p: p}
	n.pedir("POST", "/sesion/primera", `{"usuario":"admin","clave":"una-clave-larga"}`)
	otro.pedir("POST", "/sesion", `{"usuario":"admin","clave":"una-clave-larga"}`)
	if c, _ := n.pedir("POST", "/sesion/clave", `{"actual":"una-clave-larga","nueva":"otra-clave-larga"}`); c != 200 {
		t.Fatal(c)
	}
	if c, _ := otro.pedir("GET", "/tokens", ""); c != 401 {
		t.Fatal("la otra sesión sobrevivió al cambio", c)
	}
	if c, _ := n.pedir("GET", "/tokens", ""); c != 200 {
		t.Fatal("quien cambió quedó fuera", c)
	}
	for range maxFallos {
		otro.pedir("POST", "/sesion", `{"usuario":"admin","clave":"mala"}`)
	}
	if c, _ := otro.pedir("POST", "/sesion", `{"usuario":"admin","clave":"otra-clave-larga"}`); c != 429 {
		t.Fatal("no bloqueó", c)
	}
}

func TestTokenDeSoloLecturaYRotar(t *testing.T) {
	p, a := nueva(t), nuevoNodo(t)
	p.registrar("a", a)
	_, m := p.pedir("POST", "/tokens", `{"nombre":"mirar","permiso":"lectura"}`)
	token, id := m["token"].(string), m["id"].(string)
	if c, _ := p.pedir("GET", "/servicios", "", con(token)); c != 200 {
		t.Fatal(c)
	}
	if c, _ := p.pedir("POST", "/servicios", `{"cuenta":"uno","nombre":"syslog"}`, con(token)); c != 403 {
		t.Fatal("el de solo lectura creó", c)
	}
	_, m = p.pedir("POST", "/tokens/"+id+"/rotar", "")
	if c, _ := p.pedir("GET", "/servicios", "", con(token)); c != 401 {
		t.Fatal("el anterior sigue valiendo", c)
	}
	if c, _ := p.pedir("GET", "/servicios", "", con(m["token"].(string))); c != 200 {
		t.Fatal(c)
	}
	if c, _ := p.pedir("POST", "/tokens", `{"nombre":"x","permiso":"todo"}`); c != 400 {
		t.Fatal(c)
	}
}

func TestPantallaSoloDesdeIPPermitida(t *testing.T) {
	p := nueva(t)
	for _, ruta := range []string{"/", "/app.js", "/estilo.css"} {
		r := httptest.NewRequest("GET", ruta, nil)
		w := httptest.NewRecorder()
		p.h.ServeHTTP(w, r)
		if w.Code != 200 || w.Header().Get("Content-Security-Policy") == "" {
			t.Fatal(ruta, w.Code)
		}
		r.RemoteAddr = "198.51.100.9:1"
		w = httptest.NewRecorder()
		p.h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal("abierto a cualquiera", ruta, w.Code)
		}
	}
}

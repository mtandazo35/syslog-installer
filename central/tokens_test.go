package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func con(token string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
}

func TestTokenSoloGestionaServiciosYSeRevoca(t *testing.T) {
	p, a := nueva(t), nuevoNodo(t)
	p.registrar("a", a)
	c, m := p.pedir("POST", "/tokens", `{"nombre":"panel"}`)
	if c != 201 {
		t.Fatal(c, m)
	}
	token, id := m["token"].(string), m["id"].(string)
	if c, m := p.pedir("POST", "/servicios", `{"cuenta":"uno","nombre":"syslog"}`, con(token)); c != 201 {
		t.Fatal("el token no crea servicios", c, m)
	}
	for _, x := range [][2]string{{"GET", "/nodos"}, {"POST", "/nodos"}, {"GET", "/tokens"}, {"POST", "/tokens"}, {"DELETE", "/tokens/" + id}} {
		if c, _ := p.pedir(x[0], x[1], `{}`, con(token)); c != 403 {
			t.Fatal("un token entró a", x, c)
		}
	}
	if c, _ := p.pedir("GET", "/servicios", "", con(token), func(r *http.Request) { r.RemoteAddr = "198.51.100.9:1" }); c != 403 {
		t.Fatal("el token valió desde otra IP", c)
	}
	_, lista := p.pedir("GET", "/tokens", "")
	x := lista["tokens"].([]any)[0].(map[string]any)
	if x["ultimo_uso"] == nil || x["hash"] != nil || x["token"] != nil {
		t.Fatal("listado", x)
	}
	guardado, err := os.ReadFile(filepath.Join(p.dir, "estado.json"))
	if err != nil || strings.Contains(string(guardado), token) {
		t.Fatal("el token quedó guardado", err)
	}
	if c, _ := p.pedir("POST", "/tokens", `{"nombre":"panel"}`); c != 409 {
		t.Fatal("repitió el nombre", c)
	}
	if c, _ := p.pedir("DELETE", "/tokens/"+id, ""); c != 200 {
		t.Fatal(c)
	}
	if c, _ := p.pedir("GET", "/servicios", "", con(token)); c != 401 {
		t.Fatal("revocado sigue valiendo", c)
	}
}

func TestTokenCaduca(t *testing.T) {
	p := nueva(t)
	_, m := p.pedir("POST", "/tokens", `{"nombre":"temporal","dias":1}`)
	token := m["token"].(string)
	if c, _ := p.pedir("GET", "/servicios", "", con(token)); c != 200 {
		t.Fatal(c)
	}
	p.c.ahora = func() time.Time { return time.Now().Add(25 * time.Hour) }
	if c, _ := p.pedir("GET", "/servicios", "", con(token)); c != 401 {
		t.Fatal("caducado sigue valiendo", c)
	}
}

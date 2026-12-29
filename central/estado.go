package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Estados de un servicio. Solo «activo» permite consultar.
const (
	pendiente  = "pendiente"  // reservado; el nodo todavía no confirmó la cuenta
	activo     = "activo"     //
	suspendido = "suspendido" // sin consulta; los equipos siguen guardando
	enBaja     = "baja"       // sin consulta; falta que el nodo confirme la baja
)

// Nodo es un servidor de syslog registrado.
type Nodo struct {
	Nombre      string `json:"nombre"`
	Direccion   string `json:"direccion"` // a donde envían los equipos
	URLConsulta string `json:"url_consulta"`
	URLAltas    string `json:"url_altas"`
	ClaveAltas  string `json:"clave_altas"`
	Desde       int    `json:"desde"` // rango de números que administra la central
	Hasta       int    `json:"hasta"`
	Cerrado     bool   `json:"cerrado"` // no recibe servicios nuevos
}

// Servicio es lo que pide el sistema cliente: un puerto en un nodo y una llave.
type Servicio struct {
	ID        string    `json:"id"`
	Cuenta    string    `json:"cuenta"`
	Nombre    string    `json:"nombre"`
	Nodo      string    `json:"nodo"`
	Numero    int       `json:"numero"`
	Puerto    int       `json:"puerto"`
	HashClave string    `json:"hash_clave"` // la llave del cliente no se guarda
	ClaveNodo string    `json:"clave_nodo"` // interna, entre la central y el nodo
	Estado    string    `json:"estado"`
	Creado    time.Time `json:"creado"`
}

// Reserva impide reutilizar un número mientras el nodo conserve registros del servicio anterior.
type Reserva struct {
	Nodo   string    `json:"nodo"`
	Numero int       `json:"numero"`
	Hasta  time.Time `json:"hasta"`
}

// Token deja a un sistema gestionar servicios sin conocer la clave maestra.
type Token struct {
	ID        string     `json:"id"`
	Nombre    string     `json:"nombre"`
	Permiso   string     `json:"permiso"`
	Hash      string     `json:"hash,omitempty"` // el token no se guarda
	Creado    time.Time  `json:"creado"`
	Caduca    *time.Time `json:"caduca,omitempty"`
	UltimoUso *time.Time `json:"ultimo_uso,omitempty"`
}

type Datos struct {
	Usuarios  map[string]*Usuario  `json:"usuarios"`
	Tokens    map[string]*Token    `json:"tokens"`
	Nodos     map[string]*Nodo     `json:"nodos"`
	Servicios map[string]*Servicio `json:"servicios"`
	Reservas  []Reserva            `json:"reservas"`
}

// Almacen guarda el estado en un archivo que se reemplaza entero en cada cambio.
type Almacen struct {
	mu    sync.Mutex
	ruta  string
	datos Datos
}

func abrirAlmacen(dir string) (*Almacen, error) {
	a := &Almacen{ruta: filepath.Join(dir, "estado.json")}
	contenido, err := os.ReadFile(a.ruta)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(contenido, &a.datos); err != nil {
			return nil, err // un estado ilegible no se sobrescribe con uno vacío
		}
	}
	if a.datos.Usuarios == nil {
		a.datos.Usuarios = map[string]*Usuario{}
	}
	if a.datos.Tokens == nil {
		a.datos.Tokens = map[string]*Token{}
	}
	if a.datos.Nodos == nil {
		a.datos.Nodos = map[string]*Nodo{}
	}
	if a.datos.Servicios == nil {
		a.datos.Servicios = map[string]*Servicio{}
	}
	return a, nil
}

// leer ejecuta f con el estado bloqueado. f no debe modificarlo ni hacer llamadas de red.
func (a *Almacen) leer(f func(*Datos)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f(&a.datos)
}

// cambiar aplica f y guarda. Si f falla o no se puede guardar, el estado queda como estaba.
func (a *Almacen) cambiar(f func(*Datos) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	anterior, err := json.Marshal(a.datos)
	if err != nil {
		return err
	}
	if err = f(&a.datos); err == nil {
		err = a.guardar()
	}
	if err != nil {
		var copia Datos
		if json.Unmarshal(anterior, &copia) == nil {
			a.datos = copia
		}
	}
	return err
}

func (a *Almacen) guardar() error {
	contenido, err := json.MarshalIndent(a.datos, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(a.ruta), ".estado-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(contenido)
	if err == nil {
		err = tmp.Sync()
	}
	if cierre := tmp.Close(); err == nil {
		err = cierre
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), a.ruta)
}

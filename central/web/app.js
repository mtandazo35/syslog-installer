'use strict'
// Panel de la central. Todo el texto se inserta como texto, nunca como HTML.
const app = document.getElementById('app')
const modal = document.getElementById('modal')
let usuario = ''
let pestana = 'claves'

function h(etiqueta, atributos, ...hijos) {
  const e = document.createElement(etiqueta)
  for (const [k, v] of Object.entries(atributos || {})) {
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v)
    else if (v !== false && v != null) e.setAttribute(k, v === true ? '' : v)
  }
  e.append(...hijos.filter((x) => x != null && x !== false))
  return e
}

async function pedir(metodo, ruta, cuerpo) {
  const r = await fetch(ruta, {
    method: metodo,
    headers: { 'X-Panel': '1', ...(cuerpo ? { 'Content-Type': 'application/json' } : {}) },
    body: cuerpo ? JSON.stringify(cuerpo) : undefined,
  })
  const datos = await r.json().catch(() => ({}))
  if (r.status === 401 && usuario) {
    usuario = ''
    await inicio()
  }
  if (!r.ok) throw new Error(datos.error || `Error ${r.status}`)
  return datos
}

const fecha = (t) => (t ? new Date(t).toLocaleString('es-EC', { dateStyle: 'short', timeStyle: 'short', timeZone: 'America/Guayaquil' }) : '—')

function abrir(titulo, ...contenido) {
  modal.replaceChildren(h('h2', {}, titulo), ...contenido)
  if (!modal.open) modal.showModal()
}
const cerrar = () => modal.close()
const avisar = (titulo, texto) => abrir(titulo, h('p', {}, texto), h('div', { class: 'botones' }, h('button', { class: 'principal', onclick: cerrar }, 'Aceptar')))

// formulario: campos [nombre, etiqueta, atributos, opciones]; enviar recibe los valores.
function formulario(campos, textoBoton, enviar, cancelable = true) {
  const error = h('p', { class: 'mal', role: 'alert' })
  const boton = h('button', { class: 'principal', type: 'submit' }, textoBoton)
  const entradas = campos.map(([nombre, etiqueta, attrs, opciones]) => {
    const campo = opciones
      ? h('select', { name: nombre }, ...opciones.map(([v, t]) => h('option', { value: v }, t)))
      : h('input', { name: nombre, required: true, ...attrs })
    return h('label', {}, etiqueta, campo)
  })
  const f = h('form', {
    onsubmit: async (ev) => {
      ev.preventDefault()
      boton.disabled = true
      error.textContent = ''
      try {
        await enviar(Object.fromEntries(new FormData(f)))
      } catch (e) {
        error.textContent = e.message
      }
      boton.disabled = false
    },
  }, ...entradas, error, h('div', { class: 'botones' }, cancelable && h('button', { type: 'button', onclick: cerrar }, 'Cancelar'), boton))
  return f
}

function confirmar(titulo, texto, textoBoton, accion) {
  abrir(titulo, h('p', {}, texto), h('div', { class: 'botones' },
    h('button', { onclick: cerrar }, 'Cancelar'),
    h('button', {
      class: 'peligro', onclick: async () => {
        try {
          await accion()
          cerrar()
          await mostrar()
        } catch (e) {
          avisar('No se pudo completar', e.message)
        }
      },
    }, textoBoton)))
}

function mostrarSecreto(titulo, valor) {
  const caja = h('input', { class: 'secreto', readonly: true, value: valor, onfocus: (e) => e.target.select() })
  const boton = h('button', {
    class: 'principal', onclick: () => {
      caja.select()
      // Sin HTTPS el navegador no permite la API de portapapeles.
      boton.textContent = document.execCommand('copy') ? 'Copiada' : 'Selecciónela y copie'
    },
  }, 'Copiar')
  abrir(titulo, h('p', {}, 'Cópiela ahora: no se vuelve a mostrar.'), caja,
    h('div', { class: 'botones' }, boton, h('button', { onclick: cerrar }, 'Ya la guardé')))
}

function tabla(titulos, filas, vacio) {
  if (!filas.length) return h('div', { class: 'tarjeta' }, h('div', { class: 'vacio' }, vacio))
  return h('div', { class: 'tarjeta' }, h('table', {},
    h('thead', {}, h('tr', {}, ...titulos.map((t) => h('th', {}, t)))),
    h('tbody', {}, ...filas.map((celdas) => h('tr', {}, ...celdas.map((c, i) => (c instanceof HTMLTableCellElement ? c : h('td', { 'data-t': titulos[i] }, c))))))))
}
const acciones = (...botones) => h('td', { class: 'acciones' }, ...botones)
const titulo = (texto, boton) => h('div', { class: 'titulo' }, h('h1', {}, texto), boton)

const PERMISOS = { servicios: 'Servicios', lectura: 'Solo lectura' }

async function vistaClaves() {
  const { tokens } = await pedir('GET', '/tokens')
  const nueva = () => abrir('Nueva clave API', formulario([
    ['nombre', 'Nombre', { placeholder: 'panel-olt', maxlength: 64 }],
    ['permiso', 'Permisos', {}, [['servicios', 'Servicios: crear y borrar'], ['lectura', 'Solo lectura: ver estado']]],
    ['dias', 'Caduca', {}, [['0', 'Nunca'], ['30', 'En 30 días'], ['90', 'En 90 días'], ['365', 'En 1 año']]],
  ], 'Crear', async (v) => {
    const r = await pedir('POST', '/tokens', { nombre: v.nombre.trim(), permiso: v.permiso, dias: Number(v.dias) })
    await mostrar()
    mostrarSecreto(`Clave «${r.nombre}»`, r.token)
  }))
  return [
    titulo('Claves API', h('button', { class: 'principal', id: 'nueva-clave', onclick: nueva }, '+ Nueva clave')),
    h('p', { class: 'nota' }, 'Una clave por cada sistema que use la API. Se puede anular en cualquier momento.'),
    tabla(['Nombre', 'Permisos', 'Creada', 'Caduca', 'Último uso', ''], tokens.map((t) => [
      t.nombre, PERMISOS[t.permiso] || t.permiso, fecha(t.creado), t.caduca ? fecha(t.caduca) : 'Nunca', t.ultimo_uso ? fecha(t.ultimo_uso) : 'Sin usar',
      acciones(
        h('button', {
          onclick: () => confirmar('Rotar clave', `La clave actual de «${t.nombre}» dejará de valer al instante.`, 'Rotar', async () => {
            const r = await pedir('POST', `/tokens/${t.id}/rotar`)
            await mostrar()
            setTimeout(() => mostrarSecreto(`Nueva clave «${t.nombre}»`, r.token))
          }),
        }, 'Rotar'),
        h('button', { class: 'peligro', onclick: () => confirmar('Revocar clave', `«${t.nombre}» dejará de poder usar la API.`, 'Revocar', () => pedir('DELETE', `/tokens/${t.id}`)) }, 'Revocar')),
    ]), 'Todavía no hay claves.'),
  ]
}

async function vistaServidores() {
  const { nodos } = await pedir('GET', '/nodos')
  const nuevo = () => abrir('Agregar servidor', formulario([
    ['nombre', 'Nombre', { placeholder: 'syslog2' }],
    ['direccion', 'IP o dominio del servidor', { placeholder: '192.0.2.20' }],
    ['clave_altas', 'Clave de altas del servidor', { type: 'password', autocomplete: 'off' }],
  ], 'Agregar', async (v) => {
    const d = v.direccion.trim()
    await pedir('POST', '/nodos', { nombre: v.nombre.trim(), direccion: d, url_consulta: `http://${d}:9428`, url_altas: `http://${d}:9430`, clave_altas: v.clave_altas.trim() })
    cerrar()
    await mostrar()
  }))
  return [
    titulo('Servidores', h('button', { class: 'principal', onclick: nuevo }, '+ Agregar servidor')),
    tabla(['Nombre', 'Dirección', 'Estado', 'Servicios', 'Disco libre', ''], nodos.map((n) => [
      n.nombre, n.direccion,
      h('span', { class: n.responde ? 'bien' : 'mal' }, n.responde ? (n.cerrado ? 'Cerrado a altas' : 'Disponible') : 'No responde'),
      `${n.servicios} de ${n.hasta - n.desde + 1}`, n.responde ? `${n.disco_libre_porcentaje} %` : '—',
      acciones(
        h('button', { onclick: () => confirmar(n.cerrado ? 'Abrir a altas' : 'Cerrar a altas', n.cerrado ? `«${n.nombre}» volverá a recibir servicios nuevos.` : `«${n.nombre}» no recibirá servicios nuevos. Los actuales siguen igual.`, n.cerrado ? 'Abrir' : 'Cerrar', () => pedir('PATCH', `/nodos/${encodeURIComponent(n.nombre)}`, { cerrado: !n.cerrado })) }, n.cerrado ? 'Abrir' : 'Cerrar'),
        n.servicios === 0 && h('button', { class: 'peligro', onclick: () => confirmar('Quitar servidor', `Se quita «${n.nombre}» de la central. No se borra nada en el servidor.`, 'Quitar', () => pedir('DELETE', `/nodos/${encodeURIComponent(n.nombre)}`)) }, 'Quitar')),
    ]), 'No hay servidores registrados.'),
  ]
}

async function vistaServicios() {
  const { servicios } = await pedir('GET', '/servicios?ultimo_log=1')
  const estados = { activo: 'Activo', suspendido: 'Suspendido', pendiente: 'Pendiente', baja: 'Baja incompleta' }
  return [
    titulo('Servicios'),
    h('p', { class: 'nota' }, 'Los crea y los quita el sistema que usa la API. Suspender corta la consulta; los equipos siguen guardando.'),
    tabla(['Cuenta', 'Nombre', 'Enviar a', 'Estado', 'Último registro', ''], servicios.map((s) => [
      s.cuenta, s.nombre, `${s.direccion}:${s.puerto}`, h('span', { class: s.estado === 'activo' ? 'bien' : 'mal' }, estados[s.estado] || s.estado), fecha(s.ultimo_log),
      acciones(
        s.estado === 'activo' && h('button', { onclick: () => confirmar('Suspender servicio', `«${s.cuenta}» no podrá consultar sus registros.`, 'Suspender', () => pedir('POST', `/servicios/${s.id}/suspender`)) }, 'Suspender'),
        s.estado === 'suspendido' && h('button', { onclick: () => confirmar('Activar servicio', `«${s.cuenta}» podrá consultar de nuevo.`, 'Activar', () => pedir('POST', `/servicios/${s.id}/activar`)) }, 'Activar')),
    ]), 'Todavía no hay servicios.'),
  ]
}

async function vistaHistorial() {
  const { historial } = await pedir('GET', '/auditoria')
  return [
    titulo('Historial'),
    tabla(['Fecha', 'Acción', 'Sobre', 'Quién'], historial.map((l) => [fecha(l.hora), l.accion.replaceAll('_', ' '), l.objeto, l.origen]), 'Sin movimientos.'),
  ]
}

const VISTAS = { claves: ['Claves API', vistaClaves], servidores: ['Servidores', vistaServidores], servicios: ['Servicios', vistaServicios], historial: ['Historial', vistaHistorial] }

const cambiarClave = () => abrir('Cambiar contraseña', formulario([
  ['actual', 'Contraseña actual', { type: 'password', autocomplete: 'current-password' }],
  ['nueva', 'Contraseña nueva (12 o más)', { type: 'password', autocomplete: 'new-password', minlength: 12 }],
], 'Cambiar', async (v) => {
  await pedir('POST', '/sesion/clave', v)
  avisar('Contraseña cambiada', 'Las demás sesiones se cerraron.')
}))

async function mostrar() {
  if (!usuario) return
  const contenido = h('div', { class: 'contenido' }, h('p', { class: 'nota' }, 'Cargando…'))
  app.replaceChildren(h('header', {}, h('b', {}, 'API Syslog'),
    h('nav', {}, ...Object.entries(VISTAS).map(([k, [nombre]]) => h('button', { 'aria-current': k === pestana ? 'page' : false, onclick: () => { pestana = k; mostrar() } }, nombre))),
    h('button', { onclick: cambiarClave }, usuario),
    h('button', { onclick: async () => { await pedir('DELETE', '/sesion'); usuario = ''; await inicio() } }, 'Salir')), contenido)
  try {
    contenido.replaceChildren(...await VISTAS[pestana][1]())
  } catch (e) {
    contenido.replaceChildren(h('p', { class: 'mal' }, e.message))
  }
}

async function inicio() {
  if (modal.open) modal.close()
  const s = await pedir('GET', '/sesion')
  usuario = s.usuario
  if (usuario) return mostrar()
  const primera = !s.configurado
  const campos = [
    ['usuario', 'Usuario', { autocomplete: 'username', minlength: 3 }],
    ['clave', primera ? 'Contraseña (12 caracteres o más)' : 'Contraseña', { type: 'password', autocomplete: primera ? 'new-password' : 'current-password', minlength: primera ? 12 : 1 }],
  ]
  if (primera) campos.push(['repetir', 'Repita la contraseña', { type: 'password', autocomplete: 'new-password' }])
  app.replaceChildren(h('div', { class: 'tarjeta entrada' },
    h('h2', {}, primera ? 'Crear el primer usuario' : 'API Syslog'),
    primera && h('p', { class: 'nota' }, 'Con este usuario administrará las claves y los servidores.'),
    formulario(campos, primera ? 'Crear y entrar' : 'Entrar', async (v) => {
      if (primera && v.clave !== v.repetir) throw new Error('Las contraseñas no coinciden')
      const r = await pedir('POST', primera ? '/sesion/primera' : '/sesion', { usuario: v.usuario.trim(), clave: v.clave })
      usuario = r.usuario
      await mostrar()
      if (primera) document.getElementById('nueva-clave')?.click()
    }, false)))
}

inicio().catch((e) => app.replaceChildren(h('p', { class: 'mal contenido' }, e.message)))

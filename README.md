# httpproblem

**English summary.** `httpproblem` is a zero-dependency Go library implementing
RFC 9457, *Problem Details for HTTP APIs* (the RFC that obsoletes 7807). It gives
you a `Problem` type carrying the five standard members (`type`, `title`,
`status`, `detail`, `instance`) plus extension members that serialise at the JSON
root, exactly as the RFC requires; constructors for the common status codes; a
`Registry` that maps domain errors to problems through `errors.Is` and
`errors.As`, so wrapped errors need no special casing; a `Write` helper that sets
`Content-Type: application/problem+json` and guarantees the body's `status`
member equals the HTTP status line; first-class trace-id support; and a
field-level validation extension. `Problem` implements `error` and `Unwrap`, has
hand-written `MarshalJSON`/`UnmarshalJSON` with a deterministic member order, and
imports nothing outside the standard library. A client-side decoder helper,
`Retry-After` handling and problem-type registry publishing are explicitly out of
scope for v1.

---

## Estado actual

La v1 esta **implementada y probada** contra el contrato que define este README.
Lo que hay hoy:

| Cosa | Estado |
| --- | --- |
| Contrato publico (tipos, firmas, reglas de serializacion, sentinels) | Definido y congelado en este README |
| `go.mod` que resuelve (cero dependencias) | Hecho y verificado |
| `go build`, `go vet`, `gofmt` | Verde, cero warnings |
| Fixtures de conformidad y goldens | En `testdata/conformance/` |
| Logica | Implementada, solo con la biblioteca estandar |
| Tests | 143 tests de nivel superior (414 casos con subtests), incluidos los ejemplos ejecutables de godoc |

`make check` y `make cover` pasan: la cobertura de sentencias esta en 98 %, por
encima de la puerta de 90 %. Lo unico que queda sin cubrir son ramas
defensivas inalcanzables (por ejemplo, el error que `json.Marshal` no puede
devolver al codificar un `string`).

---

## Que problema resuelve y por que importa

Una API HTTP tiene que contestar dos preguntas cuando algo sale mal: *que paso*
y *que hago yo con eso*. El status code contesta la segunda a grandes rasgos y
nada mas. Lo que casi todo servicio hace es inventarse un sobre propio:

```json
{"ok": false, "error": {"code": "USR_404", "msg": "not found"}}
```

Cada equipo inventa el suyo, cada cliente escribe un parser distinto, y el
formato cambia entre el gateway, el servicio de auth y el de pagos del mismo
producto. RFC 9457 existe justamente para eso: un formato unico,
`application/problem+json`, con cinco miembros estandar y extensiones libres.

El formato es facil de leer y sorprendentemente facil de implementar mal. Las
cuatro fallas que se repiten:

1. **Las extensiones se anidan.** El RFC dice que los miembros de extension van
   **en la raiz** del objeto. Meterlos bajo `"extensions": {...}` o `"meta"` es
   lo primero que se hace, y rompe a cualquier cliente conforme. Aqui la unica
   forma de agregar una extension la pone en la raiz; no hay API para anidarla.
2. **El `status` del cuerpo no coincide con el de la linea de respuesta.** Es un
   MUST del RFC (seccion 3.1) y se rompe apenas alguien hace
   `w.WriteHeader(500)` sobre un `Problem` construido con 400. Aqui `Write`
   serializa una **copia normalizada** cuyo `status` es, por construccion, el
   codigo que se escribio en la respuesta: no hay forma de que difieran.
3. **El `Content-Type` queda en `application/json`.** Un cliente conforme
   distingue un problema de una respuesta normal por el media type. Aqui lo pone
   `Write` y no es configurable.
4. **El error de dominio se pierde o se filtra.** O el handler descarta el error
   original (y no queda nada que loguear), o lo mete tal cual en `detail` (y se
   filtra el mensaje de la base de datos al cliente). Aqui `Problem` implementa
   `Unwrap`: la causa viaja con el problema, es alcanzable con `errors.Is` y
   `errors.As`, **y nunca se serializa**.

A eso se suma lo que motiva la mitad de la libreria: traducir errores de dominio
a HTTP sin ensuciar el dominio. `Registry` es esa costura, y resuelve por
`errors.Is`/`errors.As`, o sea que un error envuelto con `fmt.Errorf("...: %w")`
se mapea igual de bien que uno desnudo.

---

## Arranque rapido

Requiere Go >= 1.24 (declarado en `go.mod`). No hay que instalar nada mas: el
modulo no tiene dependencias.

```bash
git clone https://github.com/juancgutierrezh/httpproblem
cd httpproblem
make check        # gofmt + go vet + go test ./...
```

Para usarlo en un proyecto:

```bash
go get github.com/juancgutierrezh/httpproblem@latest
```

Un handler completo:

```go
package main

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/juancgutierrezh/httpproblem"
)

// Errores de dominio: no saben nada de HTTP.
var ErrUserNotFound = errors.New("user not found")

type QuotaError struct{ Limit int }

func (e *QuotaError) Error() string { return "quota exceeded" }

// El registro es la unica pieza que conoce las dos capas.
func newRegistry() *httpproblem.Registry {
	reg := httpproblem.NewRegistry()

	reg.RegisterIs(ErrUserNotFound, func(err error) *httpproblem.Problem {
		return httpproblem.NotFound("no existe un usuario con ese id")
	})
	reg.RegisterIs(sql.ErrNoRows, func(err error) *httpproblem.Problem {
		return httpproblem.NotFound("el recurso no existe")
	})
	httpproblem.RegisterAs(reg, func(err *QuotaError) *httpproblem.Problem {
		return httpproblem.TooManyRequests("se agoto la cuota del periodo").
			With("limit", err.Limit)
	})

	return reg
}

func main() {
	reg := newRegistry()

	http.HandleFunc("/users/", func(w http.ResponseWriter, r *http.Request) {
		// El error llega envuelto y aun asi se mapea: Registry usa errors.Is.
		err := fmt.Errorf("cargando usuario 42: %w", ErrUserNotFound)
		_ = reg.WriteError(w, r, err)
	})

	log.Fatal(http.ListenAndServe(":8080", nil))
}
```

Respuesta:

```http
HTTP/1.1 404 Not Found
Content-Type: application/problem+json
X-Content-Type-Options: nosniff

{"type":"about:blank","title":"Not Found","status":404,"detail":"no existe un usuario con ese id"}
```

El `ErrUserNotFound` original sigue disponible del lado del servidor:
`errors.Is(reg.Problem(err), ErrUserNotFound)` es `true`, asi que el middleware
de logging puede registrarlo sin que el cliente lo vea nunca.

---

## API publica

Todo vive en el paquete raiz `httpproblem`. Nada de subpaquetes.

### Constantes

| Nombre | Valor |
| --- | --- |
| `MediaType` | `"application/problem+json"` |
| `TypeAboutBlank` | `"about:blank"` |
| `TraceIDMember` | `"traceId"` |
| `InvalidParamsMember` | `"invalid-params"` |
| `MemberType`, `MemberTitle`, `MemberStatus`, `MemberDetail`, `MemberInstance` | `"type"`, `"title"`, `"status"`, `"detail"`, `"instance"` |

### `Problem`

```go
type Problem struct {
	Type       string
	Title      string
	Status     int
	Detail     string
	Instance   string
	Extensions Extensions
	// campos no exportados: la causa envuelta y el error diferido
}
```

Los *receivers* estan elegidos a proposito y hay que respetarlos:

| Metodo | Receiver | Por que |
| --- | --- | --- |
| `Error() string` | `*Problem` | Solo `*Problem` es un `error`. `errors.As` se usa con `var p *httpproblem.Problem`. |
| `Unwrap() error` | `*Problem` | Idem. |
| `MarshalJSON() ([]byte, error)` | `Problem` (valor) | Asi `json.Marshal` funciona tanto con `Problem` como con `*Problem`, sea o no direccionable. |
| `UnmarshalJSON([]byte) error` | `*Problem` | Como debe ser. |
| Constructores (`With*`, `Clone`, `Normalize`) | `*Problem` | Devuelven **copia**; nunca mutan el receiver. |

El valor cero es usable: `(&httpproblem.Problem{}).Error()` devuelve
`"about:blank"` y `json.Marshal(httpproblem.Problem{})` devuelve
`{"type":"about:blank"}`.

**Constructores encadenables** (todos devuelven una copia modificada, `*Problem`):

```go
func (p *Problem) WithType(uri string) *Problem
func (p *Problem) WithTitle(title string) *Problem
func (p *Problem) WithStatus(status int) *Problem
func (p *Problem) WithDetail(detail string) *Problem
func (p *Problem) WithInstance(uri string) *Problem
func (p *Problem) WithCause(err error) *Problem
func (p *Problem) With(name string, value any) *Problem
func (p *Problem) Without(names ...string) *Problem
func (p *Problem) WithExtensions(v any) *Problem
func (p *Problem) WithTraceID(id string) *Problem
func (p *Problem) WithInvalidParams(params ...InvalidParam) *Problem
func (p *Problem) Clone() *Problem
```

**Consultas:**

```go
func (p *Problem) Error() string
func (p *Problem) Unwrap() error
func (p *Problem) StatusCode() int
func (p *Problem) TraceID() string
func (p *Problem) InvalidParams() ([]InvalidParam, error)
func (p *Problem) Normalize() *Problem
func (p *Problem) Validate() error
```

`Error()` se arma asi, y no de otra forma:

```
head   = "<status> <title>"     (se omite la parte vacia y su separador)
if head == "" { head = Type; if Type == "" { head = "about:blank" } }
if Detail != "" { head += ": " + Detail }
if causa != nil { head += ": " + causa.Error() }
```

Ejemplos exactos:

| Problema | `Error()` |
| --- | --- |
| `&Problem{}` | `about:blank` |
| `New(404, "")` | `404 Not Found` |
| `New(404, "sin usuario 42")` | `404 Not Found: sin usuario 42` |
| `New(404, "sin usuario 42").WithCause(sql.ErrNoRows)` | `404 Not Found: sin usuario 42: sql: no rows in result set` |
| `New(0, "boom")` | `about:blank: boom` |
| `New(599, "raro")` | `599: raro` (`http.StatusText(599)` es `""`) |
| `(&Problem{Type: "urn:x"}).WithDetail("d")` | `urn:x: d` |

La causa envuelta **nunca** se serializa. `Error()` es para logs.

**Normalizacion.** `StatusCode()` devuelve `Status` si esta en `[100, 599]`, y
`500` en cualquier otro caso (incluido `Status == 0`). `Normalize()` devuelve una
copia donde:

- `Status` queda fijado a `StatusCode()`;
- si `Type` es `""` o `"about:blank"` **y** `Title` es `""`, `Title` pasa a ser
  `http.StatusText(StatusCode())` (que puede quedar `""` para un codigo como
  `599`).

`Write` llama a `Normalize()`, y por eso el cuerpo y la linea de respuesta no
pueden discrepar.

### Serializacion

`MarshalJSON` escribe los miembros **en orden fijo**: `type`, `title`, `status`,
`detail`, `instance`, y despues las extensiones ordenadas por nombre en orden
de bytes ascendente. Sin espacios, sin salto de linea final.

| Miembro | Se emite |
| --- | --- |
| `type` | Siempre. `Type == ""` se escribe como `"about:blank"`. |
| `title` | Solo si `!= ""`. |
| `status` | Solo si `!= 0`. **No** se valida el rango aqui. |
| `detail` | Solo si `!= ""`. |
| `instance` | Solo si `!= ""`. |
| extensiones | Todas, en la raiz. |

El escapado sigue el de `encoding/json` por defecto: `<`, `>` y `&` salen como
`\u003c`, `\u003e` y `\u0026`; los caracteres no-ASCII salen literales (excepto
U+2028 y U+2029, que `encoding/json` escapa).

`MarshalJSON` devuelve error (siempre `*MemberError`, o el error diferido) si:

- una extension tiene nombre vacio → `errors.Is(err, ErrEmptyMemberName)`;
- una extension usa un nombre reservado → `errors.Is(err, ErrReservedMember)`;
- un valor de extension no se puede marshalar → `*MemberError` envolviendo el
  error de `encoding/json`;
- un `WithExtensions` previo fallo → ese error diferido, tal cual.

`UnmarshalJSON`:

- resetea el receiver antes de decodificar (nunca fusiona con lo anterior);
- `null` como documento completo deja el receiver intacto y devuelve `nil`;
- un documento que no es objeto JSON → `ErrNotAnObject`;
- `type` ausente → `Type = "about:blank"`. **Es la unica normalizacion de
  entrada.**
- `type`, `title`, `detail`, `instance` deben ser string o `null`; otra cosa →
  `*MemberError` con `ErrWrongType`. Un `null` se trata como ausente.
- `status` debe ser numero JSON entero que quepa en `int`, o `null`; otra cosa
  (string, fraccion, booleano) → `*MemberError` con `ErrWrongType`. El rango
  **no** se valida aqui, eso es trabajo de `Validate()`.
- todo lo demas va a `Extensions`, con los numeros decodificados como
  `json.Number` (no `float64`) y `null` como valor `nil`;
- si no hay extensiones, `Extensions` queda `nil`, no un mapa vacio;
- miembros duplicados: gana el ultimo, igual que `encoding/json`.

### `Extensions`

```go
type Extensions map[string]any

func (e Extensions) Clone() Extensions
func (e Extensions) Names() []string           // ordenados, nil si vacio
func (e Extensions) Decode(name string, dst any) error
func (e Extensions) Validate() error
func IsReservedMember(name string) bool
```

Todos los metodos son seguros sobre un mapa `nil`. `Decode` re-marshala el valor
guardado y lo decodifica en `dst` (que tiene que ser un puntero no nulo);
devuelve `ErrMemberNotFound` si el miembro no esta, y un `*MemberError` si el
valor no encaja en `dst`.

### Errores del paquete

```go
type MemberError struct {
	Member string   // nombre del miembro: "status", "invalid-params", ...
	Err    error    // uno de los sentinels, o un error de encoding/json
}
func (e *MemberError) Error() string   // `httpproblem: member "<name>": <mensaje>`
func (e *MemberError) Unwrap() error
```

Sentinels (comparar con `errors.Is`, **nunca** por texto):

| Sentinel | Cuando |
| --- | --- |
| `ErrReservedMember` | Nombre de extension que pisa un miembro estandar. |
| `ErrEmptyMemberName` | Nombre de extension vacio. |
| `ErrInvalidStatus` | `Status` distinto de 0 y fuera de `[100, 599]` (solo `Validate`). |
| `ErrWrongType` | Miembro estandar con tipo JSON equivocado (solo al decodificar). |
| `ErrNotAnObject` | El documento decodificado —o el valor que recibio `WithExtensions`— no es un objeto JSON. |
| `ErrMemberNotFound` | `Extensions.Decode` sobre un miembro ausente. |
| `ErrNilProblem` | `Write` con `p == nil`, o `WriteError` con `err == nil`. |

`Validate()` junta todos los hallazgos con `errors.Join` y devuelve `nil` si no
hay ninguno. Nunca se detiene en el primero.

### Constructores por status

```go
func New(status int, detail string) *Problem
```

Deja `Type` vacio (o sea `about:blank`), pone `Title = http.StatusText(status)`
—que es `""` para un codigo que la stdlib no conoce— y `Extensions` en `nil`.
No valida `status`.

Los 20 atajos, todos con firma `func(detail string) *Problem`. El nombre sigue
la constante de `net/http`, no la redaccion nueva de RFC 9110, para que el
`Title` que producen nunca sorprenda:

| Funcion | Status | `Title` resultante |
| --- | --- | --- |
| `BadRequest` | 400 | Bad Request |
| `Unauthorized` | 401 | Unauthorized |
| `PaymentRequired` | 402 | Payment Required |
| `Forbidden` | 403 | Forbidden |
| `NotFound` | 404 | Not Found |
| `MethodNotAllowed` | 405 | Method Not Allowed |
| `NotAcceptable` | 406 | Not Acceptable |
| `RequestTimeout` | 408 | Request Timeout |
| `Conflict` | 409 | Conflict |
| `Gone` | 410 | Gone |
| `PreconditionFailed` | 412 | Precondition Failed |
| `RequestEntityTooLarge` | 413 | Request Entity Too Large |
| `UnsupportedMediaType` | 415 | Unsupported Media Type |
| `UnprocessableEntity` | 422 | Unprocessable Entity |
| `TooManyRequests` | 429 | Too Many Requests |
| `InternalServerError` | 500 | Internal Server Error |
| `NotImplemented` | 501 | Not Implemented |
| `BadGateway` | 502 | Bad Gateway |
| `ServiceUnavailable` | 503 | Service Unavailable |
| `GatewayTimeout` | 504 | Gateway Timeout |

### `Descriptor`

Un tipo de problema reutilizable: la terna estable que el RFC pide que no varie
entre ocurrencias.

```go
type Descriptor struct {
	Type   string
	Title  string
	Status int
}

func (d Descriptor) New(detail string) *Problem
func (d Descriptor) Matches(err error) bool
```

```go
var OutOfCredit = httpproblem.Descriptor{
	Type:   "https://example.com/probs/out-of-credit",
	Title:  "You do not have enough credit",
	Status: http.StatusForbidden,
}

p := OutOfCredit.New("Your current balance is 30, but that costs 50.").
	WithInstance("/account/12345/msgs/abc").
	With("balance", 30).
	With("accounts", []string{"/account/12345", "/account/67890"})
```

`New` copia `Type` y `Status` tal cual, y usa `d.Title` si no esta vacio o
`http.StatusText(d.Status)` si lo esta. `Matches` responde si `err` es —o
envuelve— un `*Problem` cuyo `Type` es exactamente igual a `d.Type`. La
comparacion es igualdad de strings: **no** hay normalizacion de URIs. Un
`d.Type` vacio equivale a `about:blank` y viceversa.

### `Registry`

```go
type Converter func(err error) *Problem

type Registry struct{ /* no exportado */ }

func NewRegistry() *Registry
func (r *Registry) RegisterIs(target error, convert Converter) *Registry
func RegisterAs[E error](r *Registry, convert func(err E) *Problem) *Registry
func (r *Registry) SetFallback(convert Converter) *Registry
func (r *Registry) Problem(err error) *Problem
func (r *Registry) WriteError(w http.ResponseWriter, req *http.Request, err error) error
```

`RegisterAs` es funcion libre y no metodo porque los metodos de Go no pueden
tener parametros de tipo. Recibe el error concreto ya desenvuelto.

**No hay registro global.** Se crea uno por aplicacion y se inyecta. El porque
esta en `DECISIONES.md`, decision 5.

Orden de resolucion de `Problem(err)`, **gana el primero**:

1. `err == nil` → devuelve `nil`.
2. Las reglas, **en orden de registro**. Una regla cuyo matcher acierta pero cuyo
   `Converter` devuelve `nil` se salta y la busqueda sigue.
3. `errors.As(err, &p)` con `p` de tipo `*Problem` → se devuelve **tal cual**.
4. El fallback. Si tambien devuelve `nil`, se usa el 500 interno.

En los casos 2 y 4 el problema resultante recibe `err` como causa **si no tenia
una ya**. En el caso 3 se devuelve intacto (poner `err` como causa crearia una
cadena duplicada, porque `err` ya envuelve a `p`).

Consecuencia que hay que tener presente: **una regla puede tapar a un `*Problem`
envuelto**, porque las reglas corren antes. Con matchers especificos eso no pasa
nunca; con un matcher deliberadamente amplio, si.

Invariantes:

- `Problem(err) != nil` para todo `err != nil`.
- `Problem(nil) == nil`.
- El fallback por defecto devuelve un 500 con `Detail == ""`. **Nunca** copia
  `err.Error()` al `detail`: el mensaje interno no se filtra al cliente.
- `RegisterIs` entra en panico si `target` o `convert` son `nil`; `RegisterAs`
  entra en panico si `convert` es `nil`. Registrar dos veces el mismo target esta
  permitido y gana el primero.
- `SetFallback(nil)` restaura el 500 por defecto.
- El `Registry` es seguro para uso concurrente, incluso registrando mientras hay
  consultas en vuelo (se prueba con `-race`).

### Escritura HTTP

```go
const MediaType = "application/problem+json"

func Write(w http.ResponseWriter, r *http.Request, p *Problem) error
func (reg *Registry) WriteError(w http.ResponseWriter, req *http.Request, err error) error
```

`Write`, en este orden:

1. Si `p == nil`, devuelve `ErrNilProblem` **sin tocar `w`**.
2. Copia con `Normalize()`.
3. Si `r != nil`, su contexto trae trace id y la copia no tiene `traceId`, se lo
   agrega.
4. Marshala a un buffer. **Si falla, no escribe nada**: ni header, ni status, ni
   cuerpo. Devuelve el error de marshalling.
5. Pone `Content-Type: application/problem+json` y
   `X-Content-Type-Options: nosniff`, llama `WriteHeader(p.StatusCode())` y
   escribe el JSON compacto seguido de **un solo `"\n"`**.

`r` puede ser `nil` y solo se lee. No se pone `Content-Length` (lo resuelve
`net/http`) ni se toca `Retry-After`. **`Instance` no se rellena solo** con la
URL del request: ver `DECISIONES.md`, decision 4.

Diferencia que importa para los tests: `MarshalJSON` **no** lleva salto de linea
final; el cuerpo que escribe `Write` **si**, uno solo.

### Trace id

```go
const TraceIDMember = "traceId"

func ContextWithTraceID(ctx context.Context, id string) context.Context
func TraceIDFromContext(ctx context.Context) (string, bool)
func (p *Problem) WithTraceID(id string) *Problem
func (p *Problem) TraceID() string
```

La clave de contexto es de un tipo no exportado, asi que ningun otro paquete
puede pisarla. `ContextWithTraceID` entra en panico con `ctx == nil` y guarda el
id aunque sea `""`. `TraceIDFromContext(nil)` devuelve `("", false)`.
`WithTraceID("")` **elimina** el miembro. `TraceID()` devuelve `""` si el miembro
esta ausente o no es un string JSON.

### Errores de validacion

```go
const InvalidParamsMember = "invalid-params"

type InvalidParam struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

func ValidationProblem(detail string, params ...InvalidParam) *Problem
func (p *Problem) WithInvalidParams(params ...InvalidParam) *Problem
func (p *Problem) InvalidParams() ([]InvalidParam, error)
```

`ValidationProblem` produce un 422 (`Title: "Unprocessable Entity"`, `Type`
vacio) con los params en la extension. Sin params, el miembro **no aparece**.
`WithInvalidParams` **reemplaza** el miembro completo; con cero params lo
elimina. `InvalidParams()` devuelve `(nil, nil)` si el miembro esta ausente, y un
`*MemberError` si esta pero no decodifica a `[]InvalidParam`.

`InvalidParam` no tiene campo para el valor rechazado, a proposito: ver
`DECISIONES.md`, decision 6.

```go
p := httpproblem.ValidationProblem("el cuerpo no paso validacion",
	httpproblem.InvalidParam{Name: "age", Reason: "must be a positive integer"},
	httpproblem.InvalidParam{Name: "color", Reason: "must be one of green, red or blue"},
)
```

```json
{"type":"about:blank","title":"Unprocessable Entity","status":422,"detail":"el cuerpo no paso validacion","invalid-params":[{"name":"age","reason":"must be a positive integer"},{"name":"color","reason":"must be one of green, red or blue"}]}
```

### Extensiones tipadas

Dos formas, ambas terminan en la raiz del JSON:

```go
// (a) un miembro con nombre propio
p := httpproblem.TooManyRequests("cuota agotada").
	With("rateLimit", RateLimit{Limit: 100, Remaining: 0})
// -> {"...","rateLimit":{"limit":100,"remaining":0}}

// (b) aplanar un struct en la raiz
type Credit struct {
	Balance  int      `json:"balance"`
	Accounts []string `json:"accounts"`
}
p := OutOfCredit.New("saldo insuficiente").
	WithExtensions(Credit{Balance: 30, Accounts: []string{"/a/1"}})
// -> {"...","accounts":["/a/1"],"balance":30}
```

`WithExtensions` acepta cualquier valor que `encoding/json` codifique como
**objeto**: struct, `map[string]T`, o punteros a ellos. Un `nil` no hace nada.
Cualquier otra cosa (slice, numero, string, `null`) registra un error diferido
que aparece en `Validate()` y en `MarshalJSON()`, envuelto en `*MemberError` con
`Member == ""` y con `ErrNotAnObject` dentro; si el valor ni siquiera se puede
marshalar, el `*MemberError` envuelve el error de `encoding/json`. Si se encadena
mas de una llamada fallida, gana la primera: el error diferido no se pisa.

No existe ninguna API que anide las extensiones bajo una llave contenedora. Es
deliberado: seria la forma mas facil de escribir un documento no conforme.

---

## Como correr los tests

```bash
make check     # gofmt -l + go vet + go test ./...   <- la puerta de CI
make test      # solo la suite
make race      # go test -race ./...
make cover     # cobertura + puerta en 90 %
make cover-html
```

Sin `make`, todo es toolchain estandar:

```bash
go test ./...
go test -race ./...
go test -covermode=atomic -coverprofile=coverage.out ./... && go tool cover -func=coverage.out
```

### Docker y tests de integracion

**Esta libreria no necesita Docker, ni red, ni servicios externos, ni ahora ni
despues.** Es un paquete puro sobre `encoding/json` y `net/http`, y lo que se
prueba se prueba con `httptest.ResponseRecorder` en memoria. `go test ./...` en
una maquina sin demonio de Docker corre completo y en verde.

Aun asi la separacion queda montada de antemano, para que nadie la improvise:

- La suite por defecto (`go test ./...`, `make test`, `make check`) **nunca**
  toca red ni Docker. Un test que lo haga es un bug de la suite.
- Cualquier test futuro que necesite un contenedor o salir a internet va en un
  archivo con la primera linea `//go:build integration`, y se corre solo con
  `make integration` (`go test -tags=integration ./...`). Sin el tag, el archivo
  ni siquiera se compila, asi que no puede colarse.
- Hoy no hay ningun archivo con ese tag, asi que `make integration` corre
  exactamente la misma suite por defecto y no toca nada externo. Se deja el
  mecanismo montado, no una promesa.

### Cobertura

La puerta es 90 % de sentencias y vive en el `Makefile` (`COVER_MIN`). Se puede
subir: `make cover COVER_MIN=95`. Hoy la suite deja la cobertura en 98 %.

### Ejemplos ejecutables

Los ejemplos de godoc son tests: `go test` los corre y compara su salida con el
comentario `// Output:`. Los que se esperan, con estos nombres exactos:

| Funcion | Que demuestra |
| --- | --- |
| `Example` | El camino feliz de punta a punta. |
| `ExampleNew` | Constructor y `Error()`. |
| `ExampleProblem_With` | Una extension en la raiz. |
| `ExampleProblem_WithExtensions` | Aplanar un struct en la raiz. |
| `ExampleProblem_UnmarshalJSON` | Decodificar, incluida la normalizacion de `type`. |
| `ExampleWrite` | Cabeceras y cuerpo sobre `httptest.ResponseRecorder`. |
| `ExampleRegistry_WriteError` | Mapeo de un error de dominio envuelto. |
| `ExampleRegisterAs` | Mapeo por tipo con `errors.As`. |
| `ExampleDescriptor` | Un catalogo de tipos de problema. |
| `ExampleValidationProblem` | Multiples campos invalidos. |
| `ExampleProblem_Unwrap` | `errors.Is` a traves del problema. |

### Fixtures

`testdata/conformance/` trae documentos `valid_*.json` e `invalid_*.json` con su
propio README explicando cuales son goldens de salida y cuales solo entrada.

---

## Fuera de alcance (v1)

Se dice aca en vez de fingir que existe:

- **Decodificador del lado cliente.** No hay `ReadResponse(*http.Response)` ni
  `Parse([]byte)`. Hacerlo bien exige negociar el `Content-Type` (incluidos
  sufijos `+json` y parametros), limitar el tamano del cuerpo, y decidir que
  hacer cuando un 500 llega con HTML de un proxy. Es una libreria en si misma.
  Mientras tanto, `json.Unmarshal(b, &p)` funciona y esta documentado.
- **Middleware `http.Handler`.** No se incluye recuperador de panics ni
  generador de trace ids. Cada framework (chi, echo, gin, `net/http` a secas)
  quiere su propia forma, y esta libreria no va a elegir por nadie.
  `ContextWithTraceID` es el punto de enganche.
- **`Retry-After` y otras cabeceras semanticas.** `Write` pone `Content-Type` y
  `X-Content-Type-Options`, nada mas. Un 429 con `Retry-After` es una decision
  de politica del handler.
- **Negociacion de contenido y `Content-Language`.** No se mira el `Accept` del
  request ni se traducen `title`/`detail`. La i18n de mensajes es del llamador.
- **Registro publico de tipos de problema.** No se publican tipos en el IANA
  registry ni se resuelven URIs de `type` por red. `Descriptor` es local al
  proyecto que lo declara.
- **Validacion de URIs.** `Type` e `Instance` se guardan como strings y no se
  parsean con `net/url`. El RFC pide *URI references*, que incluyen referencias
  relativas; validarlas bien es mas trabajo del que aporta.
- **`ProblemDetails` con `errors` anidados / multi-problema.** Un `Problem`
  representa una ocurrencia. Para varios campos esta `invalid-params`; para
  agregar problemas heterogeneos, no hay API.
- **Soporte de `application/problem+xml`.** El RFC lo define; aqui no se
  implementa. En 2026 nadie lo pide.
- **`log/slog` integration (`LogValuer`).** Tentador y de una linea, pero fija
  un formato de log para todo el mundo. Queda para v2 si alguien lo pide.

---

## Licencia

MIT. Ver `LICENSE`.

# Decisiones tecnicas

Cada decision sigue el mismo formato: **decision**, **alternativas
consideradas**, **por que esta**. Solo se documentan las que tienen un
contraargumento real. "Usar `encoding/json`" no es una decision, es el default.

---

## 1. `MarshalJSON` se escribe a mano sobre un buffer, en vez de delegar en un struct con tags

**Decision.** `Problem.MarshalJSON` construye el documento byte a byte sobre un
`bytes.Buffer`, con un orden de miembros fijo: `type`, `title`, `status`,
`detail`, `instance`, y despues las extensiones ordenadas por nombre. No hay un
struct espejo con tags `json:"...,omitempty"`.

**Alternativas consideradas.**

- **Struct con tags y `omitempty`, mas un `map[string]any` para extensiones.**
  El problema es que `encoding/json` no sabe aplanar dos fuentes en un mismo
  objeto. Habria que marshalar el struct, marshalar el mapa, y pegar los dos
  fragmentos quitando llaves — que es escribir el marshaller a mano igual, pero
  con dos asignaciones de mas y sin control del orden.
- **Volcar todo a un `map[string]any` y dejar que `encoding/json` lo serialice.**
  Es la opcion mas corta. Pero `encoding/json` ordena las llaves de un mapa
  alfabeticamente, asi que el documento saldria
  `{"detail":...,"instance":...,"status":...,"title":...,"type":...}`: valido,
  ilegible, y con `type` —el miembro que el RFC llama identificador primario— al
  final. Ademas convierte todo valor numerico en `float64` de ida y vuelta.
- **`json.RawMessage` para las extensiones.** Traslada el problema al llamador:
  ahora tiene que marshalar el a mano.

**Por que esta.** Tres cosas que solo se consiguen escribiendo el marshaller:

1. **Orden determinista.** Los goldens de `testdata/conformance/` se pueden
   comparar byte a byte. Sin orden fijo, todo test de serializacion tendria que
   decodificar ambos lados y comparar estructuras, que es justamente el test que
   no detecta un miembro anidado donde no va.
2. **`omitempty` no sirve para `status`.** Con tags, `status: 0` desaparece por
   `omitempty`, lo cual da la casualidad de ser correcto; pero `title: ""`
   tambien desaparece, y no hay forma de distinguir "ausente" de "presente y
   vacio" cuando eso importa. Escribiendolo a mano la regla de emision de cada
   miembro esta en una linea que se lee y se prueba.
3. **La deteccion de colisiones ocurre en el unico punto por donde pasa todo.**
   Una extension llamada `"status"` produce un documento silenciosamente
   invalido con cualquier enfoque de concatenacion. Aqui `MarshalJSON` devuelve
   `*MemberError` con `ErrReservedMember` y no emite nada.

El costo es real y se acepta: hay que escapar strings correctamente. Se hace
delegando en `json.Marshal` para **cada valor individual**, nunca a mano, de
modo que el escapado es exactamente el de la stdlib (incluido el de `<`, `>` y
`&`, y el de U+2028/U+2029) y no una reimplementacion con bugs.

---

## 2. Las extensiones se decodifican con `json.Number`, no con `float64`

**Decision.** `UnmarshalJSON` usa un `json.Decoder` con `UseNumber()` para los
miembros de extension. Un `30` en el documento queda en `Extensions["balance"]`
como `json.Number("30")`, no como `float64(30)`.

**Alternativas consideradas.**

- **`float64`, el default de `encoding/json`.** Es lo que hace todo el mundo.
  Rompe en dos lugares concretos: un id de 19 digitos (un snowflake, un id de
  Twitter, un `bigint` de Postgres) pierde precision silenciosamente al pasar
  por un `float64` de 53 bits de mantisa; y `30` vuelve a salir como `30`
  gracias al formateo especial de `encoding/json`, pero `1e21` sale como `1e+21`
  y `0.1` sale con la representacion mas corta que redondea al mismo double, que
  no siempre es el texto original.
- **Decodificar cada extension a un tipo concreto declarado por el usuario.**
  Imposible en general: por definicion las extensiones son abiertas y un
  intermediario puede reenviar un documento con miembros que no conoce.

**Por que esta.** `json.Number` es un `string` con metodos: guarda **el texto
original** y lo re-emite igual. Eso convierte el round-trip en una propiedad
verificable byte a byte, no en un "casi siempre igual".

El fixture `testdata/conformance/valid_number_precision.json` existe para eso:
lleva un entero de 20 digitos y un decimal de 34, y con `float64` falla. Es la
diferencia entre un test que puede fallar y uno decorativo.

Lo que cuesta: quien lee una extension numerica recibe `json.Number` y tiene que
llamar `.Int64()` o `.Float64()`. Se compensa con `Extensions.Decode(name, &dst)`,
que re-marshala y decodifica al tipo que el llamador quiera, y esta documentado
en el README como el camino recomendado.

---

## 3. `MarshalJSON` con receiver por valor, `Error`/`Unwrap` con receiver por puntero

**Decision.** Receivers mixtos, a proposito:

```go
func (p Problem) MarshalJSON() ([]byte, error)   // valor
func (p *Problem) UnmarshalJSON([]byte) error    // puntero
func (p *Problem) Error() string                 // puntero
func (p *Problem) Unwrap() error                 // puntero
```

**Alternativas consideradas.**

- **Todo por puntero.** Es la recomendacion generica de "no mezcles receivers".
  Con `MarshalJSON` por puntero, `json.Marshal(problemValue)` **no** usa el
  marshaller: el metodo no esta en el method set de un valor no direccionable, y
  `encoding/json` cae al reflector por defecto. Resultado: un documento con
  `{"Type":"...","Title":"..."}` en PascalCase y las extensiones anidadas bajo
  `"Extensions"`. Es un bug silencioso, y aparece en cuanto alguien mete un
  `Problem` (no `*Problem`) dentro de otro struct o de un slice.
- **Todo por valor.** Entonces `Problem` (valor) implementa `error`, y
  `errors.As(err, &p)` con `var p *Problem` deja de funcionar porque el tipo
  concreto guardado en la interfaz es `Problem`, no `*Problem`. Peor: se pueden
  guardar problemas en interfaces `error` por valor y por puntero en el mismo
  programa, y `errors.As` acierta con uno y falla con el otro segun quien lo
  construyo.

**Por que esta.** La regla real detras de "no mezcles receivers" es "que el
method set no sorprenda". Aqui cada eleccion elimina una sorpresa concreta:

- `MarshalJSON` por valor: `Problem` y `*Problem` serializan igual, siempre.
- `Error`/`Unwrap` por puntero: hay **una sola** representacion de un problema
  como `error`, que es `*Problem`. `errors.As(err, &p)` con `var p *Problem` es
  la unica forma y funciona siempre.

Esta asimetria es exactamente la que usa `time.Time` (`MarshalJSON` por valor,
`UnmarshalJSON` por puntero) y esta documentada en la tabla de receivers del
README, porque quien escriba los tests necesita saberlo.

---

## 4. `Write` normaliza el status pero **no** rellena `instance`

**Decision.** `Write` serializa `p.Normalize()`, de modo que el miembro `status`
del cuerpo es por construccion el codigo de la respuesta. En cambio no toca
`instance`, aunque tenga el `*http.Request` a mano.

**Alternativas consideradas.**

- **No normalizar nada y confiar en el llamador.** Es lo que hacen casi todas
  las librerias del ecosistema: reciben un status por separado y lo escriben, y
  si el cuerpo dice otra cosa, alla el llamador. RFC 9457 seccion 3.1 dice que
  el `status` del documento tiene que ser el mismo de la respuesta; dejarlo al
  cuidado del usuario garantiza que se rompa.
- **Rellenar `instance` con `r.URL.RequestURI()`.** Es tentador y sale gratis.
  Es tambien semanticamente incorrecto: `instance` identifica **la ocurrencia**
  del problema, no el recurso. Dos peticiones fallidas al mismo endpoint tienen
  el mismo `RequestURI` y son ocurrencias distintas; el RFC lo dice explicito
  ("identifies the specific occurrence"). Ademas la URL suele llevar query
  string con datos del usuario, y quedarian dentro del cuerpo de error sin que
  nadie lo haya pedido.
- **Rellenar `instance` con un id generado.** Eso es exactamente lo que hace
  `traceId`, y meterlo tambien en `instance` es duplicar el dato en dos miembros
  con semanticas distintas.

**Por que esta.** La regla que sigue el diseno es: **`Write` corrige lo que el
RFC exige y no inventa lo que el RFC deja al autor.** El `status` es un MUST y
la libreria puede garantizarlo sin ambiguedad; `instance` es una decision de
diseno de API que depende de si el servicio tiene o no URIs de ocurrencia. Un
default plausible-pero-equivocado es peor que un campo vacio, porque el campo
vacio se nota y el default equivocado no.

Por la misma razon `Normalize` rellena `title` solo cuando `type` es
`about:blank`: ahi el RFC dice que el titulo deberia ser la frase del status, y
`http.StatusText` la tiene. Con un `type` propio, el titulo es del autor y la
libreria no tiene nada que aportar.

---

## 5. No hay registro global; el `Registry` se inyecta

**Decision.** No existe `httpproblem.DefaultRegistry` ni funciones de paquete
tipo `httpproblem.RegisterIs(...)`. Se crea un `*Registry` por aplicacion y se
pasa como dependencia.

**Alternativas consideradas.**

- **Un `DefaultRegistry` mutable a nivel de paquete**, al estilo de
  `http.DefaultServeMux`, `slog.Default()` o `expvar`. Es mas comodo: un
  `init()` en cada paquete de dominio registra sus errores y el handler llama a
  `httpproblem.WriteError(w, r, err)` sin llevar nada consigo.
- **Un registro global inmutable, congelado tras el arranque.** Quita el riesgo
  de carrera pero no el de acoplamiento.

**Por que esta.** El registro global falla en tres puntos que importan en una
libreria:

1. **Es estado compartido entre paquetes que no se conocen.** Si dos
   dependencias registran una regla para `sql.ErrNoRows` —una que quiere 404 y
   otra 409— gana la que corrio su `init()` primero, y el orden de los `init()`
   entre paquetes hermanos no esta especificado por el usuario. El bug resultante
   es no determinista y depende del grafo de importaciones.
2. **Rompe los tests en paralelo.** Cualquier test que cambie el mapeo
   contamina a los demas. Con `t.Parallel()` eso es una carrera; sin
   `t.Parallel()` es un orden implicito que alguien va a romper. Con inyeccion,
   cada test construye su registro y no hay nada que limpiar.
3. **Un registro es politica, no infraestructura.** Que `ErrNoRows` sea 404 es
   cierto en un handler de lectura y falso en uno que espera que la fila exista.
   Nada obliga a tener uno solo por proceso, y un global sugiere lo contrario.

La comodidad que se pierde es una linea: el handler recibe el registro. En Go
eso es un campo en el struct del servidor, que es donde ya viven el logger y el
pool de conexiones.

---

## 6. `InvalidParam` no lleva el valor rechazado

**Decision.** `InvalidParam` tiene exactamente dos campos, `Name` y `Reason`. No
hay `Value`, ni `Received`, ni `Actual`.

**Alternativas consideradas.**

- **Agregar `Value any`.** Es lo que pide todo el mundo la primera semana:
  ayuda muchisimo a depurar ver que llego `"veinte"` donde se esperaba un
  entero, sobre todo desde un frontend.
- **Agregar `Value` con una lista de nombres censurados** (`password`, `token`,
  `secret`, ...). Es la solucion de compromiso habitual.
- **Agregar `Value` y dejar el filtrado al llamador.** Trasladar el problema.

**Por que esta.** Un cuerpo de error es la superficie con menos control de toda
una API: se loguea en el proxy, se imprime en la consola del navegador, se pega
en un ticket de soporte, y se reenvia en el reporte de un cliente movil. Un
campo que existe para llevar entrada del usuario **va a llevar** una contrasena,
un numero de tarjeta o un token, porque justamente los campos que fallan
validacion son los que el usuario escribio mal.

La lista de nombres censurados no arregla nada: falla con `contrasena`,
`clave_1`, `pwd`, `cardNumber`, `card_number`, y con todo campo anidado cuyo
nombre no coincida. Es una defensa que solo funciona contra los casos que ya se
habian pensado, y da la falsa sensacion de estar cubierto.

Sin el campo, la libreria no puede filtrar nada porque no hay por donde. Quien
de verdad necesite el valor lo mete en `Reason` de forma explicita y consciente
(`"got a string, want an integer"` no revela el valor; `"got \"veinte\""` si, y
es una decision del autor, escrita en su codigo, visible en su revision).

El `Name` sigue siendo suficiente para lo que el consumidor tiene que hacer:
resaltar el campo en el formulario y mostrar el mensaje.

Se acepta la consecuencia: no hay paridad de features con librerias que si
llevan el valor. Queda dicho en el README y no se finge lo contrario.

---

## 7. Las reglas del `Registry` corren **antes** que la busqueda de `*Problem` envuelto

**Decision.** `Registry.Problem(err)` recorre primero las reglas registradas en
orden de registro, y solo si ninguna acierta hace `errors.As(err, &p)` con
`*Problem`. O sea: una regla puede tapar a un problema ya construido que venga
envuelto en la cadena.

**Alternativas consideradas.**

- **`errors.As(err, &p)` primero.** Es lo intuitivo: si alguien ya se tomo el
  trabajo de construir un `*Problem`, respetarlo. El costo es que deja de haber
  forma de intervenir sobre el resultado: un middleware que quiera, por ejemplo,
  convertir todo `*Problem` con `Status >= 500` en un 503 generico durante una
  degradacion, no tiene donde engancharse.
- **Ordenar las reglas por especificidad en vez de por registro.** No hay una
  metrica de especificidad: `errors.Is(err, target)` es una funcion opaca que
  puede aceptar cualquier cosa. Cualquier orden "inteligente" seria una
  heuristica que el usuario no puede predecir.
- **Detectar colisiones y entrar en panico al registrar.** Imposible en general
  por lo mismo: no se puede saber a priori si dos matchers se solapan.

**Por que esta.** De las dos propiedades posibles, se eligio la que se puede
razonar leyendo el codigo de arriba abajo: **el orden de registro es el orden de
evaluacion, y punto**. Un lector que ve la lista de `RegisterIs` sabe que gana
la primera que acierta, sin excepciones ocultas.

La otra propiedad —"un `*Problem` explicito siempre gana"— parece mas segura
hasta que se intenta escribirla: habria que decidir si gana tambien contra una
regla registrada explicitamente para el tipo concreto que lo envuelve, y ahi la
respuesta ya no es obvia para nadie.

En la practica el riesgo es teorico: una regla solo tapa un `*Problem` envuelto
si su matcher es lo bastante amplio como para aceptarlo, y los matchers amplios
se escriben a proposito. El README lo dice explicito, con las cuatro etapas
numeradas, para que quien escriba los tests pruebe justamente ese caso.

Dos detalles que acompanan la decision:

- Un `Converter` que devuelve `nil` significa "me arrepenti, sigue buscando".
  Da una via de escape para matchers amplios que necesitan inspeccionar el error
  antes de decidir, sin tener que duplicar la logica en el matcher.
- En el camino de `errors.As` el problema se devuelve **intacto**, sin agregarle
  `err` como causa. Agregarsela produciria la cadena `p' -> err -> p`, con el
  mismo problema dos veces; no es un ciclo, pero hace que un `errors.As`
  posterior encuentre un objeto distinto del que el usuario construyo.

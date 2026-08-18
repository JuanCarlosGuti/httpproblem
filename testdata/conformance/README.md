# Fixtures de conformidad

Documentos `application/problem+json` usados por los tests de round-trip y de
conformidad con RFC 9457.

Convencion de nombres:

| Prefijo | Significado |
| --- | --- |
| `valid_*.json` | El decodificador debe aceptarlo. |
| `invalid_*.json` | El decodificador debe rechazarlo con el sentinel indicado en el propio archivo mediante el nombre. |

`invalid_*` no es "JSON malformado" salvo que el nombre lo diga: son documentos
sintacticamente validos con miembros estandar del tipo JSON equivocado, que es
justo lo que el decodificador tiene que atrapar.

Casi todos los `valid_*.json` ya estan en la forma canonica que produce
`Problem.MarshalJSON` (orden de miembros fijo, sin espacios, sin salto de linea
final), de modo que sirven a la vez de entrada y de golden de salida.

Tres son entrada-solamente y traen su golden aparte, con sufijo `.canonical`:

| Entrada | Golden | Por que difieren |
| --- | --- | --- |
| `valid_rfc9457_out_of_credit.json` | `valid_rfc9457_out_of_credit.canonical.json` | Viene del ejemplo del RFC, con sangria y con las extensiones en otro orden. |
| `valid_type_absent.json` | `valid_type_absent.canonical.json` | No trae `type`; el decodificador lo normaliza a `about:blank`. |
| `valid_unicode.json` | `valid_unicode.canonical.json` | `<` y `>` salen escapados como `\u003c` y `\u003e`, igual que hace `encoding/json` por defecto. Los caracteres no-ASCII salen literales. |

`valid_number_precision.json` existe para fijar una garantia concreta: un entero
de 20 digitos y un decimal de 34 digitos tienen que salir byte a byte iguales a
como entraron. Si las extensiones se decodificaran a `float64` este archivo
falla, que es exactamente para lo que esta.

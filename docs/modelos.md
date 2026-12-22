# Modelos de Batuta: inteligencia y velocidad

> Source: [Artificial Analysis](https://artificialanalysis.ai) (Intelligence Index v5.1).
>
> Las tablas de esta página son una **foto copiada a mano el 2026-12-19**, con la que se decidió el reparto. Es también
> la tabla de respaldo de Batuta (`internal/config/modelinfo.go`): los menús ordenan con ella y muestran
> «IA 57 · 121 tok/s». Con una clave gratuita, Batuta la pone al día solo en tu PC; ver [Actualización](#actualización).
>
> Lo que de verdad decide el reparto es **tu uso real**: mira `batuta uso`.

## Qué significa cada columna

- **IA**: *Intelligence Index* v5.1 de Artificial Analysis (de 0 a 100; mezcla 9 evaluaciones de razonamiento,
  conocimiento, matemáticas y programación). Más es mejor.
- **tok/s**: velocidad de salida (tokens por segundo), medida en su API.
- **min/tarea**: minutos medios por tarea del índice. Recoge también lo que «piensa» antes de responder.
- **Terminal-Bench** y **FrontierCode**: dos de las evaluaciones de programación del índice (%), solo como referencia.
- Los precios de Artificial Analysis son de la API de pago y **no aplican**: Batuta usa tus suscripciones.

## Gemini (agy, cuota de Google)

| Modelo | IA | tok/s | min/tarea | Notas |
|---|---|---|---|---|
| Neon XHigh | **59** | 126 | 20,9 | El más inteligente de todos los que usa Batuta. Lento por lo que piensa. |
| Neon High | 57 | 121 | 14,1 | Plan B de Opus y de Sonnet. |
| Neon Medium | 51 | 122 | 7,8 | Regla `revisar`. |
| Neon Low | 39 | 123 | 3,5 | |
| Carbon High | 55 | 86 | 25,8 | El más lento de agy. Fuera del reparto (antes, plan B de Opus). |
| Carbon Medium | 53 | 85 | 22,3 | |
| Carbon Low | 50 | 74 | 20,6 | |
| Helium XHigh | 55 | 262 | 10,6 | El más rápido. Último recurso de Claude (otra cuota que Neon). |
| Helium High | 50 | — | — | Día a día: programar normal, tareas largas. |
| Helium Medium | 40 | — | — | Día a día: leer, resumir, programar pequeño. |
| Helium Low | 25 | — | — | Preguntas simples, planificador. |
| Hydrogen XHigh | 50 | 196 | 14,4 | |
| Hydrogen High | 47 | 177 | 9,1 | |
| Hydrogen Medium | 36 | 179 | 4,2 | Plan B de Helium. |
| Hydrogen Low | 22 | 176 | 1,5 | |

Programación (nivel más alto de cada uno): Terminal-Bench 4.1 — Carbon 66,2 %, Neon 65,2 %, Hydrogen 55,1 %;
FrontierCode-AA 2.0 — Neon 44,4 %, Carbon 40,6 %, Hydrogen 39,0 %. De Helium no aparecen.

## Claude (Claude Pro)

Batuta llama a Claude Code con los alias `opus`, `sonnet` y `haiku` **sin `--effort`**, así que el nivel de esfuerzo
es el que tengas configurado en Claude Code. Por eso se muestra el rango.

| Modelo | IA (low → max) | tok/s | min/tarea (low → max) |
|---|---|---|---|
| Opus 5.5 | 32 · 45 · 48 · 54 · **55** | ~108–117 | 3,6 → 28,8 |
| Sonnet 5.5 | 23 · 28 · 38 · 46 · **52** | ~133–149 | 3,4 → 38,9 |
| Haiku 5.5 | 17 · 22 · 26 · 31 · **34** | ~225–258 | 2,9 → 18,2 |

(Niveles: low · medium · high · xhigh · max.) Programación a esfuerzo máximo: Terminal-Bench 4.1 — Sonnet 65,2 %,
Opus 59,1 %, Haiku 33,3 %; FrontierCode-AA 2.0 — Opus 46,9 %, Sonnet 41,9 %, Haiku 34,9 %.

Los Claude de agy (`claude-opus-5-5-*`, `claude-sonnet-5-5-*`) llevan el esfuerzo en el nombre (low/medium/high) y
usan la cuota de Google, pero vienen **desactivados** porque su cuota en nuestro plan no está comprobada.

## Qué dice Google de cada uno (documentación de Antigravity)

- **Neon**: el modelo por defecto de las conversaciones nuevas en Pro; para lo que necesita el razonamiento más
  profundo (sistemas distribuidos, condiciones de carrera, migraciones de varios repos). Contexto hasta 512K.
- **Carbon**: también para razonamiento profundo; dentro de la cuota compartida de Gemini en Pro.
- **Helium**: rápido y eficiente, para ejecución enfocada, programar a menudo y subagentes en paralelo. Contexto
  hasta 512K. Es el de por defecto en los planes gratuitos.
- **Hydrogen**: el ejecutor por defecto del Orchestrator.
- La página no da cifras de cuota; la app muestra el % restante de 5 horas y semanal, por separado para Gemini y
  para los Claude de agy.

## Conclusiones para el reparto

- **Neon supera a Carbon** en inteligencia (57 frente a 55 en High) y es más rápido (14 frente a 26 min por tarea).
  Con la prueba de abajo, **Neon High pasa a ser el plan B de Opus** (antes Carbon High), con Helium XHigh detrás.
- A esfuerzo alto, **Helium XHigh (55) iguala a Opus a esfuerzo máximo** en el índice. Aun así, Claude sigue
  primero en universidad, planificar y redactar: el índice no mide la calidad de la redacción en español.
- **Hydrogen** es el más rápido por nivel, pero menos inteligente que Helium en el mismo nivel: bien como plan B.

## Prueba real: plan B de Opus

2026-12-19, monorepo de prueba, TUI en modo editar. Tarea: añadir `repartir(total, n)` en céntimos exactos con
validación, arreglar `conIva` y escribir tests.

| Modelo | Tokens | Tiempo | Resultado |
|---|---|---|---|
| Carbon High | 239.603 | 5 min 40 s | ✓ verificado, 5 tests |
| **Neon High** | **139.610** | **2 min 13 s** | ✓ verificado, 6 tests |
| Neon XHigh | 208.756 | 3 min 31 s | ✓ verificado, 6 tests |

Los tres escribieron código correcto y casi igual. Neon High gastó la mitad que Carbon High y tardó menos de la
mitad. (Una tarea anterior más pequeña dio lo mismo: Neon Medium 55k tokens frente a ~100k del Orchestrator.)

La segunda prueba (un plan técnico de 600 palabras) solo llegó a hacerla Carbon High (54.563 tokens, 2 min 46 s):
**la cuota de Gemini 4 se agotó** con Neon, y con ella Carbon e Hydrogen («Individual quota reached… Resets in
9h36m»). Helium siguió funcionando. Antes de agotarse, la familia Gemini 4 había gastado unos 0,65 millones de tokens
ese día (contando caché) y unos 0,26 millones el día anterior. No sabemos qué ventana se agotó: «9h36m» es más que la
de 5 horas, así que probablemente la semanal (la app de Antigravity muestra el % de cada una). Las pruebas se hicieron
con la cuenta del usuario, así que gastaron su cuota real. Una hora después **Helium también se agotó**, con la misma hora de renovación: puede que sea una cuota común de Gemini con límites distintos por familia. Al principio se concluyó que era una cuota pequeña, pero **no está medido**: ese día la cuota de las dos IAs también se
gastaba fuera de Batuta (la app, otras sesiones), así que los tokens que contó Batuta no dicen cuánto da. Neon y Carbon
se siguen reservando para revisar y para cuando Claude no tiene cuota porque son más lentos y gastan más por tarea, no
por el tamaño de la cuota. (Corregido el 2026-12-22.)

## Actualización

Con una clave gratuita de Artificial Analysis, Batuta descarga las puntuaciones al abrirse, en segundo plano y como mucho
una vez por semana, de su **API oficial gratuita** (`/api/v2/language/models/free`):

```bash
batuta modelos clave          # guarda la clave (una sola vez) y descarga los datos
batuta modelos                # actualiza ahora
batuta modelos clave quitar   # borra la clave
```

La clave se crea en https://artificialanalysis.ai/api-key-management-redirect (plan Free, sin pagar nada).

- **Dónde se guarda**: los datos en `~/.local/state/batuta/puntuaciones.json` (unos pocos KB: solo los modelos que conoce
  Batuta) y la clave en `~/.config/batuta/artificialanalysis.key`, que solo puede leer tu usuario. También vale la variable
  `AA_API_KEY`. La clave solo se envía a Artificial Analysis; a las CLIs de IA no les llega esa variable.
- **Sin clave o sin internet** se usan los últimos datos descargados o la tabla de respaldo.
- Lo que la API no devuelve se queda como estaba. Si pasa a otra versión del índice, no se mezclan las dos escalas.
- El rango de Claude solo cambia si llegan los niveles low y max de la misma versión.
- Solo cambian los menús: el reparto (`defaults.yaml`) no se toca nunca.

**Por qué no se publican los datos**: las [condiciones](https://artificialanalysiscdn.com/legal/ProDataPlatformTerms.pdf)
(v1.1) cubren también el nivel gratuito. Permiten el uso interno y citar datos sueltos con atribución, pero no reproducirlos
en público «in a structured, tabular, or machine-readable format» (§2.3). Por eso no hay un workflow que los suba al repo.

## Fuentes

- Artificial Analysis, páginas de cada modelo (Intelligence Index v5.1):
  [Neon](https://artificialanalysis.ai/models/gemini-4-neon),
  [Carbon](https://artificialanalysis.ai/models/gemini-4-carbon),
  [Helium](https://artificialanalysis.ai/models/gemini-helium),
  [Hydrogen](https://artificialanalysis.ai/models/gemini-4-hydrogen),
  [Opus 5.5](https://artificialanalysis.ai/models/claude-opus-5-5),
  [Sonnet 5.5](https://artificialanalysis.ai/models/claude-sonnet-5-5),
  [Haiku 5.5](https://artificialanalysis.ai/models/claude-haiku-5-5).
- [Documentación de modelos de Antigravity](https://antigravity.google/docs/models).
- Otras fuentes consultadas dan cifras de versiones anteriores del índice y no coinciden entre sí; por eso aquí solo
  se usan las de Artificial Analysis v5.1.

# Modelos de Batuta: para qué se usa cada uno

> Aquí no hay cifras de Artificial Analysis: sus condiciones no permiten publicarlas en tablas. Con una clave gratuita las
> ves en tus menús; ver [Puntuaciones en los menús](#puntuaciones-en-los-menús).
>
> Lo que de verdad decide el reparto es **tu uso real**: mira `batuta uso`.

## Gemini (agy, cuota de Google)

- **Neon**: revisar (Medium, regla `revisar`) y plan B de Opus y de Sonnet (High).
- **Helium**: el día a día. High, programar normal y tareas largas; Medium, leer, resumir y programar pequeño; Low,
  preguntas simples y el planificador; XHigh, último recurso de Claude (otra cuota que Neon).
- **Hydrogen**: plan B de Helium.
- **Carbon**: fuera del reparto. En nuestra prueba hizo lo mismo que Neon gastando más y tardando más.

## Claude (Claude Pro)

Batuta llama a Claude Code con los alias `opus`, `sonnet` y `haiku` **sin `--effort`**, así que el nivel de esfuerzo
es el que tengas configurado en Claude Code. Por eso los menús enseñan un rango.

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

- **Neon High es el plan B de Opus** (antes, Carbon High), con Helium XHigh detrás: ver la prueba de abajo.
- **Claude sigue primero en universidad, planificar y redactar**: los índices no miden la calidad de la redacción en
  español.
- **Hydrogen** responde rápido: bien como plan B de Helium.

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

## Puntuaciones en los menús

Con una clave gratuita de Artificial Analysis, Batuta descarga las puntuaciones al abrirse, en segundo plano y como mucho
una vez por semana, de su **API oficial gratuita** (`/api/v2/language/models/free`). Los menús ordenan con ellas y enseñan
«IA» (*Intelligence Index*, de 0 a 100) y «tok/s» (velocidad de salida):

```bash
batuta modelos clave          # guarda la clave (una sola vez) y descarga los datos
batuta modelos                # actualiza ahora
batuta modelos clave quitar   # borra la clave
```

La clave se crea en https://artificialanalysis.ai/api-key-management-redirect (plan Free, sin pagar nada).

- **Dónde se guarda**: los datos en `~/.local/state/batuta/puntuaciones.json` (unos pocos KB: solo los modelos que conoce
  Batuta) y la clave en `~/.config/batuta/artificialanalysis.key`, que solo puede leer tu usuario. También vale la variable
  `AA_API_KEY`. La clave solo se envía a Artificial Analysis; a las CLIs de IA no les llega esa variable.
- **Sin internet** se usan los últimos datos descargados. **Sin datos**, los menús ordenan por familia y nivel de esfuerzo
  (criterio nuestro, en `internal/config/models.go`) y no enseñan puntuaciones.
- Lo que la API no devuelve se queda como estaba. Si pasa a otra versión del índice, no se mezclan las dos escalas.
- El rango de Claude solo cambia si llegan los niveles low y max de la misma versión.
- Solo cambian los menús: el reparto (`defaults.yaml`) no se toca nunca.

**Por qué no se publican los datos**: las [condiciones de la API](https://artificialanalysiscdn.com/legal/ProDataPlatformTerms.pdf)
(v1.1) cubren también el nivel gratuito. Permiten el uso interno y citar datos sueltos con atribución, pero no reproducirlos
en público «in a structured, tabular, or machine-readable format» (§2.3) ni ofrecerlos dentro de un producto (§2.4 c). Las de
la [web](https://artificialanalysis.ai/terms-of-use) tampoco dejan copiar su contenido (§2.2 d). Hasta el 2026-12-22 aquí y en
`modelinfo.go` había una tabla copiada a mano: se quitó por eso. No volver a añadirla.

## Fuentes

- [Documentación de modelos de Antigravity](https://antigravity.google/docs/models).
- Puntuaciones de los menús: [Artificial Analysis](https://artificialanalysis.ai).

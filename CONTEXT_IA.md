# CONTEXT_IA — Estado, plan y decisiones de Batuta

> **Plan de ataque por fases: [PLAN.md](PLAN.md).**
>
> **Léeme primero.** Este archivo es la memoria compartida del proyecto, tanto
> para nosotros como para cualquier IA que trabaje en el repo. **Actualízalo al
> terminar cada sesión de trabajo** (sección "Estado actual" + "Bitácora").

---

## ⛔ REGLA Nº 1 — NUNCA APIs DE PAGO

Batuta usa **única y exclusivamente las suscripciones que ya tenemos** (Claude Pro,
Antigravity/Google) a través de sus CLIs oficiales. **Prohibido**: claves de API,
SDKs de pago, Bedrock/Vertex, proveedores que cobren por token, o cualquier cosa
que pueda generar un cargo. Si una tarea no se puede hacer con lo que tenemos,
no se hace (o se usa otra IA de las que tenemos).

Cómo lo garantiza el código (`internal/provider/nopaid.go`):
- A las CLIs **nunca** les llega ninguna variable de API (`ANTHROPIC_API_KEY`,
  `GEMINI_API_KEY`, `*_API_KEY`, Bedrock, Vertex…): se eliminan del entorno.
  Comprobado: `claude` con una clave en el entorno pasa a `authMethod: api_key` (pago);
  a través de Batuta sigue en `claude.ai` (suscripción).
- Antes de usar `claude` se verifica `claude auth status` → solo se permite
  `authMethod: claude.ai` + suscripción. Si no, se bloquea (`ErrPaidAPI`).
- `agy` no tiene comando de estado; la protección es quitar `GEMINI_API_KEY` /
  `GOOGLE_API_KEY` del entorno (su modo "API key" depende de ellas).

---

## 1. Qué es Batuta

Un orquestador de terminal (estilo Claude Code / agy) que **combina varias IAs
usando las suscripciones del usuario, no APIs de pago por token**. Ejemplo:
Gemini lee 300 páginas de documentación → Claude hace el plan → una IA barata
ejecuta subtareas → otra revisa.

**Objetivos**
1. **Ahorrar cuota/tokens**: cada tarea va a la IA/modelo más barato que la haga bien.
2. **Lo mejor de cada IA**: contexto enorme de Gemini, razonamiento/código de Claude, etc.
3. **Automático por defecto, controlable siempre**: el router decide solo, pero el
   usuario puede forzar IA/modelo, aprobar el plan o cambiar reglas.
4. **Extensible**: añadir una IA nueva = escribir un adaptador, nada más.

**Regla legal (términos de servicio)**: Batuta **solo ejecuta las CLIs
oficiales** (`claude`, `agy`, …) en la máquina del usuario y con su propia sesión.
**Nunca** extraer tokens OAuth, llamar a endpoints internos, hacer de proxy,
compartir cuentas ni ofrecerlo como servicio en la nube con suscripciones ajenas.

---

## 2. Decisiones tomadas (y por qué)

| Decisión | Elección | Motivo |
|---|---|---|
| Nombre | **Batuta** (comando `batuta`) | La batuta del director: dirige varias IAs como una orquesta. El repo se llama Batuta desde el 2026-12-20 (antes FusionIA; GitHub redirige los enlaces viejos). Módulo de Go: `github.com/Miguelas00/Batuta`. |
| Forma de trabajar | **Rama + PR por fase**, demo grabada, visto bueno antes de seguir | El usuario aprueba cada fase; checkpoints visuales a mitad de las fases grandes. Ver PLAN.md. |
| Lenguaje | **Go** | Binario único sin runtime (fácil de distribuir), rápido, concurrencia nativa (goroutines para varias IAs en paralelo), tipado y memoria segura, biblioteca estándar muy completa. |
| TUI (fase 2) | **Bubble Tea + Lip Gloss + Bubbles + Glamour** (charmbracelet) | El estándar en Go para TUIs modernas tipo Claude Code / agy; Glamour renderiza markdown. |
| Versión de Go | Fijada en `mise.toml` (1.27.5) | Mismo toolchain para los dos. |
| Integración con IAs | Ejecutar CLIs oficiales en modo no interactivo con salida JSON | Cumple ToS, no depende de APIs, parseo fiable. |
| Proveedores iniciales | `claude` (Claude Code) y `agy` (Antigravity) | Son las suscripciones que tenemos. Gemini CLI no se usa por ahora. |
| Unidad de routing | **(proveedor, modelo)** | `agy` también da Claude Sonnet/Opus con la cuota de Google → si se agota Claude Code, se puede seguir con Claude vía agy. |
| Estrategia de reparto | **Universidad y planificar → Opus** (plan B: Gemini Neon High, luego Helium XHigh); **programar difícil y redactar → Sonnet** (plan B: Gemini Neon High, luego Helium XHigh); **revisar → Gemini Neon Medium**; **todo lo demás → Gemini Helium** (low/medium/high según tarea; plan B: otra familia de Gemini) | Gemini cuesta menos por llamada y su cuota va aparte de la de Claude (el tamaño de cada una no está medido: ver §7); Claude Pro es justo y su cuota es de toda la cuenta. `high` solo como plan B de Claude (piensa de más). Claude 5.5 de agy responde, pero su cuota no está comprobada → desactivado por defecto. (Reparto revisado el 2026-12-18 al desaparecer Gemini Flash y el 2026-12-19 con datos de Artificial Analysis y una prueba real: ver docs/modelos.md.) |
| Memoria de conversación | Cada IA **reanuda su propia sesión** (`--resume` / `--conversation`); a la que entra a mitad se le pasa **solo lo que se perdió** (máx. ~16k caracteres, mensajes recortados a 2.500) | No reenviar nunca la conversación entera: ahorra tokens. Verificado con Claude y agy. |
| Seguimientos | Un mensaje sin tipo claro ("hazlo más corto") **sigue con la misma IA** | Evita cambios de IA innecesarios (cada cambio cuesta pasar contexto). |
| Universidad | Hace falta una palabra **fuerte** (práctica, memoria, TFG, TFM, enunciado, rúbrica, entregable); "asignatura", "profesor"… solo suman | Una mención suelta ("mi asignatura favorita") no debe gastar Opus. |
| Orquestación | Flujos YAML + planificador automático; **la IA de cada paso la decide el router**, no el planificador; el usuario aprueba el plan | Control y gasto predecible. El planificador solo propone pasos y tipos. |
| Planificador | **Gemini Helium Low** (antes Flash Low) en carpeta vacía con `--json-schema` | Flash High piensa de más (~160 s, 29k tokens) para el mismo plan; Low tarda ~7 s. Carpeta vacía: no se pone a explorar. |
| Paso a paso | Cada paso recibe **solo los resultados** de los pasos que necesita (máx. 24k caracteres cada uno) y los adjuntos solo si los lee | El caro (Opus) nunca recibe el material completo, solo la ficha de Gemini. |
| Modo ligero | Solo en tareas claramente de texto (palabras clave de traducir/redactar, o pasos de flujo sin archivos); en el chat se queda en la carpeta del proyecto | Las sesiones de Claude van ligadas a la carpeta: cambiarla rompería `--resume`. Ante la duda, con herramientas. |
| Cuota | Fuente: `rate_limit_event` de Claude; parar al 95 % | Mejor no llegar al tope (y nunca al uso extra de pago). |
| Caché | Solo planes/planificador, 24 h. En los pasos que leen el proyecto, la clave incluye el árbol de git: si el código cambia, no se reutiliza | En el chat repetir una pregunta suele significar "otra respuesta". |
| Router v1 | **Reglas por palabras clave + tamaño de entrada**, sin llamar a ninguna IA para decidir | Decidir no gasta cuota y es predecible. Las reglas viven en YAML y el usuario las cambia. |
| Estado de cuotas y uso | **Global** en `~/.local/state/batuta/` (`quota.json`, `usage.jsonl`), no por proyecto | Las cuotas son de la cuenta, no del proyecto. `BATUTA_STATE_DIR` lo cambia (tests/demos). |
| Cuota de agy | Por **grupo**: Neon + Carbon + Hydrogen («Gemini 4») comparten una; Helium otra; los Claude de agy otra (supuesta). El cooldown sale del «Resets in…» del error | Visto el 2026-12-19 al agotarse Gemini 4 (Helium siguió funcionando una hora más). |
| Commit automático | `autocommit: false` por defecto. Tras una edición verificada (o sin nada que verificar; nunca si falla): `git commit --only` con solo los archivos de la IA, mensaje de Helium Low (respaldo «Batuta: <petición>»), nunca push. No lo hace si esos archivos ya tenían cambios tuyos antes de la edición o cambiaron después. `/deshacer` quita el commit si sigue siendo el último | Revisado con Codex: 2 de 3 puntos ciertos (archivos tocados durante la verificación, hash vacío), arreglados; falso: que altere el índice al añadir archivos nuevos. |
| Fotos guardadas | `/guardar`, `/volver`, `/guardados` y la pila de `/deshacer` (máx. 20) se guardan como commits sueltos apuntados por `refs/batuta/guardados/*` y `refs/batuta/deshacer/*` | Sobreviven al cerrar Batuta y a `git gc`, sin ramas ni historial nuevo y sin subirse con `git push`. Antes de deshacer se guarda el estado actual como `auto-<fecha>` (máx. 5). |
| Mapa del proyecto | `mapa_repo: true`: al empezar una edición con agy (sin sesión), `internal/repomap` le pasa los archivos de código (`git ls-files`) con sus funciones y tipos públicos, máx. 12k caracteres; Claude no lo recibe | Medido con Helium Medium (2 tareas × 2 rondas): 44,2k → 35,2k tokens (−20 %), 16 → 12,5 s. En LunaWindow ocupa ~10,5k caracteres. |
| ACP (`agy acp`) | **Aparcado** | Medido el 2026-12-20: 1,8 s por llamada frente a 4,5 s de `--print`, mismos tokens. En tareas reales (30 s–5 min) es un 1–10 %, y exige proceso vivo y gestionar permisos. |
| Extras de Claude | `claude_extras: minimo` por defecto: `--disable-slash-commands --strict-mcp-config` (sin skills, comandos ni MCP del usuario; CLAUDE.md sí). `todo` para proyectos con skills | Medido con Haiku: 34.385 → 22.536 tokens por llamada (−34 %) con el mismo modelo. |
| Cuota de Claude | Por **cuenta** (si se agota, todos sus modelos); en agy, por **grupo** (fila anterior) | Así funciona cada suscripción. Configurable en `internal/usage` (`accountWide`). |
| Errores y fallback | Cuota agotada / sin sesión / no instalada / **modelo que ya no existe** (`ErrModel`) → **siguiente IA**. Cualquier otro error → para | No gastar cuota de otra IA repitiendo un fallo que no es de cuota. Si el usuario fuerza una IA, nunca se cambia. |
| Confianza en proyectos | `batuta confiar` aprueba un proyecto (con o sin `.batuta/`); se guarda el hash de `.batuta/` (o `sin-archivos`) | Un repo ajeno no ejecuta su `.venv`, `uv` ni `verificar:` sin permiso. Si `.batuta/` cambia o aparece, hay que volver a aprobar. Sin aprobar no se usa `python` global si hay `.venv`: daría fallos falsos que la IA intentaría «arreglar». |
| Programas de un repo | `agy --print` ejecuta sin preguntar los hooks, MCP y plugins de `.agents/` y `.agent/` (en la carpeta y hasta la raíz del repo) y no tiene opción para evitarlo (`disableAllHooks` no existe). `trust.Programs` los busca antes de **cada** llamada, junto a `.claude/settings.json`, `.mcp.json` y los programas de `.git/config` (filtros, `hook.*.command`, firma, ssh…), también los de los submódulos. Los hooks de commit se enseñan y vigilan en `batuta confiar`, pero no bloquean. Sin aprobar: no se llama a `agy` y no se sacan fotos con git si hay programas; no hay commit automático; Claude va con `--setting-sources user`. Aprobado: el hash los incluye y Claude va con `user,project` (nunca `settings.local.json`) | Comprobado el 2026-12-22 con repos de prueba. Abrir un repo ajeno no debe ejecutar nada suyo. |
| Releases | Etiqueta `vX.Y.Z` → `release.yml` (tests sin permisos de escritura, luego GoReleaser con versión fija). **Nunca reutilizar un número**: siempre uno nuevo (v0.3.1, v0.3.2…) | El proxy de módulos de Go guarda cada versión para siempre: mover una etiqueta haría que `go install …@latest` diera el código viejo y errores de checksum. |
| Seguridad de ejecución | Nunca `sh -c`; argumentos directos; límite de salida; timeouts; sin `--dangerously-skip-permissions` por defecto | Evitar inyección de comandos y procesos descontrolados. |

---

## 3. Arquitectura

```
Usuario (TUI / CLI)
      │
 ORQUESTADOR   divide la petición en tareas y las encadena (flujos)
      │
   ROUTER      elige (proveedor, modelo) por reglas + cuotas + coste; el usuario puede forzar
      │
 ADAPTADORES   claude · agy · (futuro: gemini, codex, ollama…)  → interfaz provider.Provider
      │
 ESPACIO COMPARTIDO  .batuta/: plan, resúmenes, caché, registro de uso
```

**Ideas clave de ahorro**
- Pasar **resúmenes**, no textos completos, entre IAs.
- Compartir por **archivos** en `.batuta/` en vez de reenviar contexto en cada prompt.
- **Reanudar sesiones** (`--resume` / `--conversation`) en lugar de abrir nuevas.
- **Caché** por hash (tarea + entradas).
- **Pocas llamadas**: cada llamada tiene un coste fijo alto (ver §5).

**Control del usuario**
- `@claude …`, `@agy:gemini-helium-low …` para forzar.
- Preferencias en config (`siempre claude para código`).
- Modo "aprobar plan" antes de ejecutar.
- El router siempre explica su elección.

---

## 4. Estructura del repo

```
cmd/batuta/main.go              CLI: TUI (sin argumentos, -c para continuar), prompt, route, providers, quota, config
internal/cache/                 caché de pasos de planes (24 h)
internal/orchestrator/          planes, flujos (flows/*.yaml embebidos), planificador automático y ejecutor
internal/conversation/          conversaciones: turnos, sesiones por IA, contexto perdido, guardado en disco
internal/app/                   une proveedores + config + router + cuotas (lo usan CLI y TUI)
internal/tui/                   interfaz interactiva (Bubble Tea)
internal/provider/provider.go   interfaz Provider + tipos + errores (ErrQuota, ErrAuth, ErrNotInstalled)
internal/provider/exec.go       ejecución segura de CLIs (sin shell, límites, detección de "inicia sesión")
internal/provider/claude/       adaptador Claude Code
internal/provider/agy/          adaptador Antigravity
internal/gitsafe/               foto de seguridad del proyecto con git (diff / deshacer)
internal/verify/                compila y prueba tras editar; autocorrección
internal/config/                config YAML (defaults.yaml embebido + global + proyecto)
internal/router/                clasificador de tareas, reglas, @override, explicación
internal/runner/                ejecuta la cadena con fallback y registra uso
internal/usage/                 usage.jsonl + quota.json (estado global), estadísticas
internal/modelwatch/            lista de modelos de cada CLI: avisa de nuevos y de retirados
internal/safetext/              limpia secuencias de escape de textos ajenos antes de enseñarlos
internal/repomap/              mapa del proyecto (archivos y funciones públicas) para Gemini al editar
demos/fase-N.sh / .tape         demo reproducible de cada fase (vhs → GIF)
docs/flujos.md                  cómo crear flujos propios; docs/ejemplos/ con flujos de ejemplo
internal/aadata/                puntuaciones de Artificial Analysis (API gratuita, semanal, solo en local)
docs/modelos.md                 para qué se usa cada modelo, pruebas del reparto y puntuaciones en los menús (sin cifras de AA)
PLAN.md                         plan de ataque por fases
CONTEXT_IA.md                   ESTE archivo
CLAUDE.md / AGENTS.md           apuntan aquí para que Claude Code y agy lo lean solos
```


---

## 5. Datos verificados de las CLIs (2026-11-19)

**Claude Code** `claude` (v2.1.328)
- Llamada: `claude -p --output-format json [--model opus|sonnet|haiku] [--resume <id>] [--permission-mode plan]`, **prompt por stdin**.
- JSON: `result`, `session_id`, `is_error`, `subtype`, `usage{input_tokens, output_tokens, cache_read_input_tokens, cache_creation_input_tokens}`, `modelUsage{<modelo>: …}`.
- Coste fijo observado: **~20k tokens por llamada** (system prompt, mayormente en caché). ~6 s con haiku.
- No hay comando para listar modelos → usamos alias.

**Antigravity** `agy` (v1.5.12)
- Llamada: `agy --print=<prompt> --output-format json [--model X] [--conversation <id>] [--mode plan]`.
- ⚠️ **No lee el prompt por stdin** y `-p` seguido de otro flag falla: el prompt debe ir pegado (`--print=...`). Límite práctico ~128 KB por argumento en Linux → para documentos grandes, pasar **rutas de archivos**, no el contenido.
- JSON: `conversation_id`, `status` ("SUCCESS"), `response`, `usage{input_tokens, output_tokens, thinking_tokens, cache_read_tokens, total_tokens}`.
- `agy models` (formato `id<TAB>nombre`). **2026-12-18** (Gemini Flash ya no existe): `gemini-4-carbon-{low,medium,high}`,
  `gemini-4-neon-{low,medium,high,xhigh}`, `gemini-helium-{low,medium,high,xhigh}`, `gemini-4-hydrogen-{low,medium,high,xhigh}`,
  `gemini-pro-orchestrator[-neon]`, `claude-opus-5-5-{low,medium,high}`, `claude-sonnet-5-5-{low,medium,high}`.
  Probados con una llamada corta: Helium, Hydrogen, Neon, Carbon y Claude Sonnet 5.5 responden (2–4 s, ~16k tokens).
- Modelo inexistente: sale con código 1, `status: "ERROR"` y `error: "invalid model selection … is not recognized as a known model"`
  → Batuta lo trata como `ErrModel` y pasa a la siguiente IA. `batuta providers` avisa si la config usa modelos que ya no están.
- Coste fijo observado: **~16k tokens por llamada** (2026-12-18; antes ~10k); latencia 2–4 s en respuestas cortas.
- Extras útiles: `--json-schema` (salida estructurada), `agy acp` (servidor Agent Client Protocol, para integración persistente futura).

---

## 6. Roadmap

### Fase 0 — Base ✅
- [x] Repo, Go con mise, estructura, CONTEXT_IA.md

### Fase 1 — Núcleo: config, router y control manual ✅ (aprobada y mergeada, PR #1)
- [x] Interfaz `Provider` + adaptadores `claude` y `agy`
- [x] Config (`~/.config/batuta/config.yaml` + `.batuta/config.yaml`), `batuta config [init]`
- [x] Router v1 por reglas (tipo de tarea + tamaño de entrada) con explicación
- [x] `@proveedor[:modelo]` y `-provider/-model` para forzar
- [x] Fallback automático (cuota / sin sesión / no instalada) + memoria de cuota (`batuta quota`)
- [x] Registro de uso en `usage.jsonl`
- [x] Adjuntos `-f` (la IA los lee del disco; cuentan para el tamaño de entrada)
- [x] `batuta route` / `-dry-run` (decidir sin gastar)
- [x] **Bloqueo de APIs de pago** (entorno limpio + verificación de suscripción de Claude)
- [x] `batuta quota mark <destino> [5h]` para avisar a mano de que una IA está sin cuota
- [ ] GIF de la demo (falta instalar `vhs` + `ttyd`; el script `demos/fase-1.sh` ya funciona)

### Fase 2 — TUI estilo Claude Code (rama `fase-2-tui`, PR #2) — núcleo hecho, esperando visto bueno
- [x] `batuta` abre la TUI (Bubble Tea + Lip Gloss + Glamour); `batuta -c` continúa la última conversación
- [x] Estilo Claude Code/agy: conversación en el historial de la terminal + zona fija abajo
- [x] Tarjeta de bienvenida con logo arriba a la derecha, IAs disponibles, modo, carpeta y conversación
- [x] Caja de texto abajo del todo, crece con el texto; barra de estado (AUTO/MANUAL, tokens, última IA)
- [x] Menú al escribir `/` (comandos), `/usar ` (IAs con flechas) , `/reanudar ` (conversaciones) y `@` (IA para un mensaje)
- [x] **Memoria de conversación**: cada IA reanuda su sesión; si entra otra IA recibe solo lo que se perdió (recortado);
      los seguimientos sin tipo claro siguen con la misma IA; guardadas en disco (0600), `/nueva`, `/reanudar`
- [x] Comandos: /ayuda /usar /auto /nueva /reanudar /adjuntar /quitar /modelos /ruta /uso /cuota /limpiar /salir
- [x] Respuestas en vivo (`stream-json`): vista previa con las últimas líneas + qué está haciendo la IA (leyendo, editando…)
- [x] Pantalla limpia al entrar
- [x] Adjuntar archivos desde la TUI: `/adjuntar` con explorador de carpetas en el menú, `/quitar`; la IA los lee del disco
- [x] GIF de la demo: `demos/fase-2.gif` (grabar: `mise exec vhs@0.12.1 ttyd@1.7.7 -- vhs demos/fase-2.tape`, usa solo Gemini)

### Fase 3 — Orquestación (rama `fase-3-orquestacion`, PR #3) — completa, esperando visto bueno
**Primera mitad (hecha):**
- [x] `internal/orchestrator`: planes con pasos, dependencias, validación (ciclos, máx. 8) y asignación de IA por el router
- [x] Flujos incluidos (YAML embebido): `memoria`, `investigar`, `programar`; el usuario puede añadir los suyos
      en `~/.config/batuta/flujos/` o `.batuta/flujos/` (mismo nombre = sustituye al incluido)
- [x] Planificador automático `/plan`: Gemini Flash Low + `--json-schema` en carpeta vacía (~7 s, ~11k tokens)
- [x] Pantalla de aprobación en la TUI: ↑↓ paso, ←→ cambiar IA, `e` instrucciones, Enter ejecutar, Esc cancelar; gasto previsto
- [x] Ejecutor secuencial: cada paso recibe solo los resultados que necesita; adjuntos solo a los pasos que leen;
      salidas en `.batuta/runs/<fecha>-<título>/` (plan.md + un .md por paso); solo pasos `edits` pueden editar
- [x] Progreso en vivo (✓ ⠸ ·) y resultado final en markdown; el resultado entra en la conversación (se puede seguir)
**Segunda mitad (hecha):**
- [x] Pasos independientes en paralelo (máx. 3); si uno falla se cancelan los demás
- [x] CLI: `batuta flujos`, `batuta flujo <nombre> "…"`, `batuta plan "…"` (con confirmación o `-y`, `-dry-run`)
- [x] Guía `docs/flujos.md` + ejemplo `docs/ejemplos/estudiar.yaml` (validado por test)
- [x] GIF de la demo (`demos/fase-3.gif`)

### Fase 4 — Ahorro y estadísticas (rama `fase-4-ahorro`, PR #4) — completa, esperando visto bueno
- [x] **Modo ligero** (⚡): tareas de solo texto sin herramientas ni MCP (`--tools "" --strict-mcp-config`) y, si no hay
      sesión que mantener, en carpeta vacía. Claude: ~34k → ~3,7k tokens por llamada. Pasos de flujo que no leen archivos
      (Opus redactando la memoria) ≈ 7k. `modo_ligero: false` lo desactiva. ⛔ Nunca `--bare` (exige API key de pago).
- [x] **Cuota real de Claude** leída del `rate_limit_event` de stream-json (5 h y semanal + renovación): barra de estado,
      bienvenida, `/cuota`, `batuta quota`. El router deja de usar Claude al llegar a `parar_al` (95 %).
      ⛔ Si la cuenta empieza a cobrar «uso extra» (overage), se bloquea Claude.
- [x] **Estadísticas**: `/uso` y `batuta uso [-dias N]` (por IA, modelo, tipo, día; % hecho por Gemini; ahorro del modo ligero)
- [x] **Caché** de pasos de planes y planificador (24 h, `cache_horas`): relanzar un plan reutiliza pasos idénticos
      (clave incluye el contenido de los adjuntos). `n` en la aprobación / `-sin-cache` para rehacer.
- [x] **Avisos de gasto**: estimación por llamada con la mediana de tu uso real; si una tarea de Claude supera `aviso_tokens`
      (100k) se pide confirmación (Enter / `g` = hacerla con Gemini / Esc). El plan enseña la estimación por paso.
- [ ] Cuota de agy: su CLI no la informa (solo la app); pendiente si algún día la expone

### Mejoras del reparto (plan de 4 fases, 2026-12-19) ✅ (PR #15-#18)
- [x] Avisos de modelos nuevos o retirados de agy (`internal/modelwatch`)
- [x] ~~`batuta ranking`~~ (quitado el 2026-12-20)
- [x] `docs/modelos.md` (Artificial Analysis), menús por inteligencia, plan B de Claude = Neon High → Helium XHigh
- [x] Cuota agotada de agy: texto real, cooldown con «Resets in…», cuota por grupo
- [x] ~~«Pregúntale a Gemini»~~ (quitado el 2026-12-20)

### Fase 5 — Más IAs
- [ ] Gemini CLI, Codex CLI (ChatGPT), Ollama (local, gratis)
- [ ] ACP (`agy acp`): medido el 2026-12-20, aparcado (solo ~2,7 s por llamada)

---

## 7. Estado actual y siguiente paso

**Estado (2026-12-22)**: todo está mergeado en `main`, incluidos el plan de 4 fases y el plan 2 (Claude sin extras, mapa
del proyecto, `/guardar`/`/volver`, commit automático). El ranking y «pregúntale a Gemini» se quitaron en la poda.
> Para que esto no quede desfasado, aquí no se escribe «rama actual» ni «pendiente de mergear»: el estado de cada PR
> se ve en GitHub. La historia detallada está en la bitácora (§9).

**Suscripciones**: solo **Claude Pro y Google/Gemini (vía agy)**. Descartados: Codex (no hay ChatGPT: sería API de pago),
Ollama (el PC no soporta modelos locales) y Gemini CLI (no funciona).

**Qué hay en `main`** (fases 1-5 y mejoras posteriores, PR #1-#19):
- Router por reglas con fallback por cuota y por modelo inexistente (`ErrModel`); modelos de agy: Helium (día a día),
  Neon (revisar y plan B de Claude), Helium XHigh (último recurso de Claude), Hydrogen (plan B de Helium); Carbon fuera
  del reparto (más lento y gasta más que Neon); Claude 5.5 de agy desactivado. Datos: docs/modelos.md.
- TUI, memoria de conversación, flujos y `/plan`, modo ligero, cuota real de Claude, caché y estadísticas.
- **Programar** (el uso principal; p.ej. LunaWindow): modo editar con foto git (`/diff`, `/deshacer`), verificación y
  autocorrección, monorepos (solo los subproyectos tocados), `uv`/pytest/unittest, Claude sin terminal
  (`--disallowedTools Bash`), `/revisar` y `revisar_tras_editar`.
- **Seguridad**: nunca APIs de pago; `batuta confiar` (también sin `.batuta/`) para cargar config/flujos del proyecto y usar
  su `.venv`/`uv`; dependencias al día (Snyk limpio).
- **Reparto con datos** (PR #15-#18): avisos de modelos nuevos/retirados, `docs/modelos.md` y menús por inteligencia, y
  cuota agotada de agy por grupo (`agy:gemini-4`, `agy:gemini-helium`) con su hora de renovación.
- **Plan 2** (PR #22-#26): Claude sin skills ni MCP (`claude_extras`), mapa del proyecto para Gemini (`mapa_repo`),
  `/guardar`, `/volver`, `/guardados`, `/deshacer` persistente y commit automático opcional (`autocommit`).
- **Release actual: v0.4.4** (2026-12-23, 6 plataformas + `checksums.txt`; `/reparto` y «Quién hizo qué»). También siguen
  publicadas la v0.4.3 y la v0.4.2 (esta, sin los arreglos de seguridad de la cuarta auditoría); las anteriores se borraron, v0.3.2 a v0.4.1 por llevar cifras de Artificial Analysis en el binario (sus
  etiquetas de git siguen). Repo
  `Miguelas00/Batuta` (la carpeta local sigue siendo `~/Work/FusionIA`). `install.sh` con `curl`
  probado. `main` protegida en GitHub (regla «Proteger main»: sin borrar la rama ni `force push`). **No crear etiquetas
  `v*` sin que el usuario lo pida.**

**Cuotas (revisado el 2026-12-22)**: no hay datos para decir qué suscripción da más. El «Gemini 4 tiene poca cuota» salió
de pruebas en las que la cuota también se gastaba fuera de Batuta (app, otras sesiones), y esas pruebas usaron estados
temporales: el `usage.jsonl` real casi no tiene llamadas. Para medirlo: usar Batuta unos días y comparar `batuta uso` con
el % de la app de Antigravity y `/cuota` de Claude. ⛔ Antigravity ofrece «AI Credits» de pago al agotar la cuota:
deben seguir **desactivados** en la cuenta (Batuta no puede controlarlo desde la CLI).

**Pendiente inmediato**: nada. Las pruebas gastan la cuota real del usuario: avisar antes de las que gasten mucho de
Gemini 4 y usar Helium para las rutinarias.

**Siguiente paso**: el usuario va a usar Batuta de verdad unos días (en LunaWindow, `batuta confiar` una vez; Claude no
toca LunaWindow para pruebas: usar repos de prueba en el scratchpad). Después, según lo que vea: `agy acp` (Gemini ~10×
más rápido), otra release, o arreglar lo que haya apuntado. Vigilar la cuota de Neon/Carbon en la app de
Antigravity. Más ideas en [ROADMAP.md](ROADMAP.md).

**Forma de trabajar acordada con el usuario** (respetarla en los próximos chats):
- Responder siempre en **español**.
- Por fases: rama + PR por fase, checkpoint visual a mitad de las fases grandes, **visto bueno antes de seguir**.
- Subir cada avance a GitHub (commits pequeños) y actualizar este archivo al acabar.
- Probar con Gemini (`@agy:gemini-helium-low`) o `batuta route`; gastar Claude lo mínimo.
- Los GIFs son opcionales: no perder tiempo con ellos.

**Pendientes conocidos**
- La sesión de `agy` puede caducar: Batuta lo detecta (`ErrAuth`) y pasa a otra IA; hay que volver a abrir `agy` para iniciar sesión.
- Cuota agotada de agy: texto real visto el 2026-12-19 («Individual quota reached… Resets in 9h36m58s», código 3,
  `RESOURCE_EXHAUSTED`). Cuotas de agy por grupo: Neon + Carbon + Hydrogen («Gemini 4») comparten una; Helium otra; los
  Claude de agy, supuestamente otra. El de Claude Code sigue siendo una suposición.
- Coste fijo observado por llamada: claude ~20–25k tokens, agy ~10–22k.
- **GIFs con vhs**: `Wait+Screen` no sigue el scroll (si la salida ocupa más que la pantalla nunca encuentra el
  texto); usar `Sleep` fijo tras ejecutar. Los GIFs son un extra: no invertir mucho tiempo en ellos (pedido del usuario).
- En agy la cuota va **por grupo de modelos** (2026-12-19: con Gemini 4 agotado, Helium seguía funcionando; antes, con Flash, se vio por modelo).
- Límites de agy: ventana de **5 horas** + límite **semanal**, por familia de modelo. La app muestra el % restante
  (2026-11-19: Gemini Flash ~99 % libre; Claude y Opus de agy agotados). Idea fase 4: leer ese % automáticamente.
- `disabled` acepta proveedores enteros o modelos concretos; `enabled` los reactiva desde la config personal.
  Claude Sonnet/Opus 5.5 de agy vienen desactivados por defecto (responden, pero su cuota en nuestro plan no está comprobada).

---

## 8. Cómo trabajar en el repo

```bash
mise install                    # instala Go fijado en mise.toml
go test ./...                   # tests
go build -o bin/batuta ./cmd/batuta
./bin/batuta                    # interfaz interactiva
./bin/batuta providers          # comprueba CLIs y modelos
./bin/batuta route "Planifica X" # qué IA elegiría (no gasta cuota)
./bin/batuta "Resume esto" -f doc.md
./bin/batuta "@agy:gemini-helium-low hola"
./demos/fase-1.sh               # demo completa de la fase 1
```

Requisitos: tener `claude` y/o `agy` instalados **y con sesión iniciada**.

**Probar sin gastar Claude** (su cuota es la más justa): usa `batuta route` (no gasta nada) o fuerza Gemini
con `@agy:gemini-helium-low` en las pruebas reales. Ojo con las frases de prueba: palabras como
"práctica" o "memoria" mandan la tarea a Opus.

**Convenciones**
- Código y comentarios en español; identificadores en inglés.
- Cada IA nueva = subpaquete en `internal/provider/<nombre>/` que implemente `Provider`.
- Tests de parseo con salidas reales recortadas (sin IDs sensibles).
- Nada de shell en ejecución de procesos; nada de secretos en el repo.
- Commits pequeños y descriptivos; actualizar este archivo al acabar.

---

## 9. Bitácora

- **2026-12-23** — **Release v0.4.4** con `/reparto` y «Quién hizo qué» (PR #49). Resumen probado con Gemini Helium Low real.
- **2026-12-23** — **`/reparto` y «Quién hizo qué»** (`feat/reparto-y-resumen`). `/reparto` elige con las flechas la IA
  principal de cada tipo de tarea y la guarda en `~/.config/batuta/reparto.yaml` (`internal/config/reparto.go`). Se aplica como
  una regla nueva justo antes de la que ya encajaba (`SetReparto`): los planes B siguen, `entrada-enorme` conserva su
  prioridad y las reglas de un proyecto aprobado mandan. Los pasos de flujos con `use:` no cambian. Al acabar una petición
  con más de una llamada, la TUI imprime quién hizo cada parte (`internal/tui/jobs.go`; punto único en `Update`). Los
  tokens del mensaje del commit automático ya cuentan en la sesión. «Uso de memoria» (o «memoria RAM», «gasta
  memoria»…) es programar, no universidad. Hecho entre Claude y agy (Helium Medium).
- **2026-12-23** — **Release v0.4.3** con la cuarta auditoría (PR #47). **Snyk** no analiza `go.mod` («Failed to process
  go.mod») desde la PR #31, que subió Go a 1.27.5: falla el control de las PR que tocan `go.mod`, y en Projects se queda el
  último resultado bueno (0 avisos) sin avisar. Causa probable, sin confirmar: no admite esa versión de Go. No volver a
  1.27.4 (GO-2026-7038); mientras tanto vale `govulncheck`, que se ejecuta en la CI. Repetir «Retest now» más adelante.
- **2026-12-22** — **Cuarta auditoría** (`fix/auditoria-4`, ocho rondas). Seguridad: hooks, MCP y
  plugins de un repo sin aprobar (ver §2, «Programas de un repo»); `apiKeyHelper` o claves en `.claude/settings.json` del
  proyecto (regla nº 1) → Claude solo con los ajustes del usuario; secuencias de escape en respuestas, errores, rutas y
  etiquetas (`internal/safetext`). Fallos: una edición cancelada o fallida ya se puede deshacer; sesión caducada de Claude
  o agy → se abre otra con el contexto; un plan no pisa la sesión de la conversación; cerrar la terminal mata las CLIs;
  herramienta no instalada o proyecto sin tests ya no cuenta como fallo; `python3` si no hay `python`; un flujo YAML roto no
  quita los incluidos. Revisado con agy (Neon Medium): 6 de 7 puntos ciertos (falso: que agy suba por encima de `.git`).
  Los proyectos ya aprobados que tengan alguno de esos archivos hay que volver a aprobarlos una vez.
  Sin comprobar: el texto real de Claude al agotar la cuota. Idea: `agy usage` enseña la cuota de Gemini.
- **2026-12-22** — **Release v0.4.2** con las PR #41 y #44 (puntuaciones solo en local y sin cifras en el repo).
- **2026-12-22** — **Fuera las cifras de Artificial Analysis** (`fix/quitar-cifras-aa`): se quitan la tabla de respaldo de
  `modelinfo.go` y las de `docs/modelos.md`, porque sus condiciones no permiten publicarlas (ni en el repo ni dentro del
  binario). Sin datos descargados, los menús ordenan por familia y esfuerzo (también los Claude de agy) y no enseñan
  puntuaciones; con `batuta modelos clave`, igual que antes. **No volver a añadir cifras suyas al repo.** Siguen en el
  historial de git; las releases que las llevaban (v0.3.2 a v0.4.1) se borraron.
- **2026-12-22** — **Release v0.4.1** con el flujo `programar` nuevo (PR #42). A vigilar al usarlo (no tocar sin datos):
  la revisión no recibe el diff (lee los archivos), e implementar con Helium High puede quedarse corto en cambios
  complejos (se puede cambiar a Neon High o Sonnet en la aprobación).
- **2026-12-22** — **Puntuaciones de Artificial Analysis al día** (`feat/sync-modelos-aa`, PR #41): `internal/aadata`
  descarga la API gratuita (`/api/v2/language/models/free`) una vez por semana al abrir la TUI y la guarda en
  `~/.local/state/batuta/puntuaciones.json`; `config.UseModelData` la pone por encima de la tabla de respaldo. Clave con
  `batuta modelos clave`. Nunca toca `defaults.yaml`. Descartado un workflow que abría una PR semanal: las condiciones del
  nivel gratuito no permiten publicar los datos y el repo es público. Los tests ya no dependen del orden de las puntuaciones.
- **2026-12-22** — **Flujo `programar` nuevo** (`feat/programar-verificado`): Gemini Helium High analiza, Claude planifica
  en modo ligero (solo con el análisis, sin ver el proyecto), Gemini implementa siguiendo el plan y Batuta verifica al
  acabar el paso (`verify: true`, `Hooks.Verify` desde la TUI con la foto de git). Si falla, Gemini corrige en su misma
  sesión y el último intento va a Sonnet (`app.FixTarget`, compartido con el chat); si sigue fallando, el plan se para
  sin gastar la revisión. Gemini Neon Medium revisa al final. La verificación del último paso se reutiliza (no pasa los
  tests dos veces). La CLI (`batuta flujo`) no verifica (sin foto). Tests con IAs falsas y con la CLI falsa (`go test`
  real). **Cuotas revisadas**: «Gemini 4 tiene poca cuota» no está medido (ver §7).
- **2026-12-22** — **Release v0.4.0** tras las PR #38 (tests con CLI falsa) y #39 (`/deshacer [archivo…]`, `/compactar`).
  Siguiente paso acordado: usar Batuta unos días antes de añadir más; luego, el flujo de programar nuevo y podar comandos
  que no se usen (hay 25).
- **2026-12-22** — **Comodidad en la TUI: `/deshacer [archivo…]` y `/compactar`** (`feat/tui-comodidad`):
  `gitsafe.Snapshot.RestoreFiles` y `SelectChanges` permiten revertir solo archivos concretos de la última edición
  (soporta espacios/comillas, rutas relativas a `WorkDir` o a la raíz, symlinks sin seguir la hoja, `archivo → carpeta`
  y `carpeta → archivo`, aviso de archivos omitidos y de autocommit intacto, y mantiene la foto en la pila). `/compactar`
  (`internal/tui/compact.go`, `Conversation.Transcript`/`Compact`) resume conversaciones largas en modo ligero (respetando
  `/usar`) y limpia las sesiones de Claude/Gemini para abrir sesión nueva con solo ese resumen como contexto. Revisado en
  5 rondas independientes hasta 0 errores.
- **2026-12-21** — **Tests con CLI falsa** (`test/cli-falsa`): el binario de los tests hace de `claude` y `agy`
  (`internal/tui/fakecli_test.go`, en Go: vale para Linux, macOS y Windows). Sigue un guion por test, apunta los argumentos
  y contesta con el JSON real, también `auth status` y `models`. `drive()` ejecuta la TUI de verdad (tareas, verificación,
  autocorrección, `/deshacer`). Casos: editar → falla → corregir en la misma sesión → `/deshacer`; fallback por cuota y
  parada con otros errores; plan de dos pasos con caché; proyecto sin aprobar. Comprueba los permisos (agy sin comandos,
  Claude sin terminal, `--setting-sources user`). Encontró un fallo real: relanzar un plan en el mismo segundo fallaba
  («file exists» en `.batuta/runs`); arreglado con sufijo `-2`, `-3`…
- **2026-12-20** — **Tercera auditoría** (`fix/auditoria-3`): `claude auth status` y `agy models` en una carpeta propia 0700
  (no en `/tmp` compartido); `inside()` resuelve enlaces (repo/ext → /etc ya no abre /etc); la caché usa el prompt original
  (`CachePrompt`) cuando los adjuntos van copiados; `ExecLines` da el motivo real con líneas enormes; `/revisar` saca la
  lista y el diff de la misma foto (`ChangesTo` + `DiffPaths`); Claude nunca con terminal (`--disallowedTools Bash` en
  todos los modos salvo el ligero, que ya va sin herramientas); `.venv` con ruta absoluta. Borrada la release v0.3.1.
- **2026-12-20** — **Release v0.3.2** tras la segunda auditoría y el cambio de nombre del repo.
- **2026-12-20** — **Segunda auditoría** (`fix/auditoria-2`) y **repo renombrado a Batuta** (módulo `github.com/Miguelas00/Batuta`;
  `/recompilar` acepta los dos nombres). Autocommit: Helium solo ve el diff de los archivos de la IA (`DiffPaths`). AutoPlan:
  una respuesta ilegible o un plan no válido se borran de la caché y el 2.º intento pregunta de verdad. `claude auth status`
  y `agy models` en una carpeta temporal. Sin aprobar, también se bloquea `verificar:` de la config global; `/recompilar`
  exige proyecto aprobado y el `go.mod` de Batuta. agy siempre con `--settings` sin comandos; `/editar off` pasa solo lectura
  de verdad (probado con Haiku en modo plan: contesta y lee igual, ~68k tokens). Adjuntos de fuera del proyecto siempre
  copiados a una carpeta temporal. `ExecLines` avisa de líneas > 32 MiB, `Restore` en dos pasadas, `CheckArgs`, límite
  de 24 KiB en Windows.
- **2026-12-20** — **Casos borde de la auditoría** (`fix/casos-borde`): verify sigue con Python/Make si `package.json` no
  tiene tests y guarda solo el último MiB de salida; agy con prompts > 100 KiB los lee de un archivo 0600 en una carpeta
  temporal propia (`--add-dir` solo a ella; probado con Helium Low en modo normal y plan: OK, ~80k tokens); autocommit
  fallido en repo sin commits no deja archivos en el índice; `/deshacer` restaura antes de mover HEAD; la caché borra lo
  caducado al abrir; `batuta uso -dias` ≥ 1; `Thousands` con negativos. Actions a Node 24 (checkout v7, setup-go v7,
  goreleaser-action v7) con SHA fijado.
- **2026-12-20** — **Release v0.3.1** con los casos borde (#34) y el README (#33); borradas la release y la etiqueta v0.3.0
  (el usuario pidió republicar con el mismo número; no se hizo porque el proxy de Go ya guardaba v0.3.0). Actions con
  Node 24. Regla «Proteger main» en GitHub. Batuta instalado en `~/.local/bin` con `install.sh`.
- **2026-12-20** — **Release v0.3.0**: mergeadas las 3 PR de la auditoría (#29-#31) y publicada la primera release con
  GoReleaser v2.20.6 (test 30 s, release 57 s). `curl … install.sh | sh` instala `batuta 0.3.0`.
- **2026-12-20** — **Auditoría, PR 3 (fallos y release)** (`fix/auditoria-bugs`): `.venv` con ruta absoluta (monorepos);
  mensajes de planes atados a su ejecución (uno cancelado no rompe el siguiente) y sin panic con ←→ sin opciones; sin
  guardar la sesión de un paso ligero; la suscripción de Claude no cachea cancelaciones; agy: «limit» ya no es cuota y
  detecta «inicia sesión»; caché y estado con escritura atómica única (`internal/atomicfile`); stderr ruidoso no hace fallar;
  grupo de procesos al cancelar (sin huérfanos); «rediseña»; recortes UTF-8. **Go 1.27.5** (govulncheck: GO-2026-7038 en
  `encoding/json`). CI nueva (`ci.yml`: vet, test -race, govulncheck, gitleaks); release con permisos mínimos y GoReleaser
  fijo (v2.20.6); `install.sh` solo compila desde main si GitHub dice que no hay release y comprueba la suma exacta.
- **2026-12-20** — **Auditoría, PR 2 (seguridad)** (`fix/auditoria-seguridad`): `/revisar` y autocommit no mandan a la IA ni
  commitean archivos con claves (`gitsafe.DiffWithout`, `app.SecretPaths`); Claude en proyectos sin aprobar con
  `--setting-sources user` y `--strict-mcp-config`; agy sin ningún comando permitido (probado: edita igual, 21 s); pasos de
  flujo que no editan en solo lectura; `.batuta/runs` sin seguir enlaces y con 0700/0600; detección de secretos con ruta
  absoluta, sin mayúsculas y más patrones; adjuntos sueltos en `$HOME` o `/` se copian a una carpeta temporal en vez de
  `--add-dir` de todo `$HOME`. Codex: 2 de 2 puntos ciertos (fallar cerrado y nombres repetidos), arreglados.
- **2026-12-20** — **Auditoría, PR 1 (críticos)** (`fix/auditoria-criticos`): en un proyecto sin aprobar, verify ya no
  ejecuta nada (make, npm, cargo, go test o pytest ejecutan código del repo): los comandos salen bloqueados y `batuta confiar`
  los enseña. `gitsafe.Changes` con `-z` (rutas con tildes, ñ o espacios rompían `/deshacer`, `/volver` y autocommit) y
  `--literal-pathspecs` en `git restore`. Etiquetas de fotos en una línea; nombres saneados en `batuta confiar`.
- **2026-12-20** — **Secretos e instalación** (`feat/secretos`): `-f` y `/adjuntar` rechazan archivos con pinta de claves
  (`app.IsSecretFile`: `.env*` salvo plantillas, `*.pem`, `*.key`, `id_rsa*`, `credentials*.json`, `.netrc`, `~/.ssh/`…);
  `-secretos` y `/adjuntar!` lo permiten. `install.sh` compila con `go install …@main` si aún no hay release (probado: 16 s).
- **2026-12-20** — **Arreglos de una revisión externa y poda** (`fix/revision-plan2`). Fuera «pregúntale a Gemini»
  (`internal/mcpserver`, `batuta mcp`, `gemini_para_claude*`: apagado, sin probar y podía mandar `.env` a Gemini) y el
  ranking (`batuta ranking`, `/ranking`, eventos `verificacion`). Arreglos: el commit automático comprueba los archivos
  justo antes del commit (no antes de esperar el mensaje); `/revisar` automático aunque no haya commit; diff recortado sin
  partir UTF-8; `autocommit_mensaje: ia|simple`; el mapa del repo pasa a solo rutas si no caben las funciones (antes era
  código muerto); fotos automáticas con milisegundos y sin foto si no hay nada que cambiar. Compactado: `idle()` y
  `fileList()` en la TUI.
- **2026-12-20** — **Plan 2, fase 5** (`feat/autocommit`): `autocommit`, `gitsafe.CommitChanges/UndoCommit/DirtyBefore/ChangedSince`,
  el commit se apunta en la pila de `/deshacer` (también tras reabrir). Prueba real del mensaje con Helium Low: «Corrige la
  operación de Suma para sumar en lugar de restar». **Plan 2 terminado.**
- **2026-12-20** — **Plan 2, fase 4** (`feat/guardar-volver`): `gitsafe.Keep/List/Find/Drop/Trim` y comandos `/guardar`,
  `/volver`, `/guardados [borrar <nombre>]`. `/deshacer` funciona con ediciones de sesiones anteriores. Test de la TUI de
  principio a fin (guardar → romper → volver → reabrir → deshacer → volver a la foto automática).
- **2026-12-20** — **Plan 2, fases 2 y 3**. ACP medido y aparcado (ver §2). Mapa del proyecto (`feat/mapa-repo`):
  `internal/repomap` (Go, Python, JS/TS, Rust; sin tests ni vendor; respeta .gitignore), opción `mapa_repo`, solo agy,
  solo al empezar una edición. Medida previa en una copia del repo: −20 % de tokens y tiempo.
- **2026-12-19** — **Plan 2, fase 1** (`feat/claude-minimo`): `claude_extras: minimo|todo`. Medido con dos llamadas a Haiku:
  normal 34.385 tokens, sin skills ni MCP 22.536 (−11.849 por llamada). Por defecto `minimo`; el servidor de «pregúntale a
  Gemini» se sigue pasando (`--strict-mcp-config` deja solo el de `--mcp-config`). `/uso` cuenta el ahorro. El modo ligero
  también lleva `--disable-slash-commands`. Uso de Claude al medir: 83 % (5 h) y 75 % (semana).
- **2026-12-19** — **Fase 4 del plan** (`feat/mcp-gemini`): «pregúntale a Gemini». `batuta mcp` es un servidor MCP (stdio,
  JSON-RPC, sin dependencias) con la herramienta `preguntar_a_gemini(pregunta, archivos)`. Con `gemini_para_claude: true`,
  `app.Run` escribe un `--mcp-config` temporal (0600, se borra al acabar) y le pasa a Claude `--allowedTools
  mcp__batuta__preguntar_a_gemini` (no en modo ligero ni con `--json-schema`). Gemini responde en solo lectura, sesión
  limpia, desde la carpeta del proyecto, con la cadena `gemini_para_claude_usar` (solo agy: Validate rechaza Claude para
  que no se llame a sí mismo). Tope por tarea (`gemini_para_claude_max`, 3; máx. 10), rutas dentro del proyecto (también
  tras resolver enlaces), máx. 20 archivos, respuesta recortada a 20k caracteres. Viabilidad: `claude -p` con un servidor
  MCP local funciona (Haiku, 5 s). Prueba real: Claude llamó a la herramienta, pero **toda la cuota de Gemini estaba
  agotada** (Helium se agotó ~1 h después que Gemini 4, con la misma hora de renovación) y Claude siguió solo con `grep`
  (bien, pero 245k tokens de Haiku: cada consulta añade turnos). Pendiente: repetir cuando vuelva la cuota de Gemini.
- **2026-12-19** — **Fase 3 del plan** (`feat/tabla-modelos`): `docs/modelos.md` con el Intelligence Index v5.1 de
  Artificial Analysis y la documentación de Antigravity (copiado a mano: sus términos prohíben leerlo con programas).
  `internal/config/modelinfo.go`: los menús, `/modelos` y `batuta providers` ordenan por inteligencia y muestran
  la puntuación y los tok/s (Claude, con su rango, porque Batuta no le pasa `--effort`). Prueba real: Neon High hizo lo mismo
  que Carbon High con la mitad de tokens y tiempo → **plan B de Opus = Neon High, luego Helium XHigh**. **Fallo
  encontrado**: agy sin cuota sale con código 3 y Batuta no lo reconocía (se paraba en vez de pasar a la siguiente IA).
  Arreglado: `IsQuotaMessage`, el cooldown sale del «Resets in…» del mensaje y la cuota de agy se apunta por grupo
  (`agy:gemini-4`, `agy:gemini-helium`, `agy:claude`). La cuota de Gemini 4 se agotó tras ~0,65 M tokens de Batuta ese día (+~0,26 M el anterior); *corregido el 2026-12-22*: no prueba que sea pequeña, porque también se gastaba fuera de Batuta. Ojo con las pruebas, que gastan la cuota real del usuario.
- **2026-12-19** — **Fase 2 del plan** (`feat/ranking`): la TUI apunta en `usage.jsonl` el resultado final de cada edición
  verificada (`event: verificacion`, `verified: ok|fallo`, `fixes`), a nombre de la IA y la regla de la edición original
  (no de la que autocorrigió). `batuta ranking [-dias 30]` y `/ranking`: por regla y modelo, llamadas, tokens y tiempo
  medios y % de ediciones que pasan a la primera. Sugiere (nunca cambia) poner otra IA primero si, con ≥10 ediciones
  verificadas de cada una, aprueba ≥10 puntos más a la primera o igual (±5) gastando ≤80 % de tokens. Los eventos no
  cuentan en `/uso` ni en la estimación de gasto.
- **2026-12-19** — **Plan de 4 fases aprobado** (modelos nuevos, ranking por uso real, tabla de Artificial Analysis, MCP
  «pregúntale a Gemini»). **Fase 1** (`feat/modelos-nuevos`): `internal/modelwatch` guarda la lista de modelos de cada CLI
  (`modelos-<proveedor>.json` en el estado global); la TUI la comprueba en segundo plano al abrirse (como mucho una vez al
  día; `agy models` tarda ~1,8 s) y avisa de modelos nuevos (durante 7 días) y de los que usan tus reglas pero ya no
  existen. `batuta providers` marca «(nuevo)». Nunca cambia las reglas solo. Claude no necesita nada: usa alias.
- **2026-12-19** — README al día (PR #12). Ramas ya mergeadas borradas en GitHub y en local. §7 reescrita para que no
  quede desfasada tras cada merge (sin «rama actual»).
- **2026-12-19** — **`/revisar` (rama `feat/revisar`)**: comando `/revisar [en qué fijarse]` que manda el diff de la última
  edición (o lo no commiteado, con `gitsafe.HeadSnapshot`, incluidos archivos nuevos) a la regla `revisar` (Gemini Neon Medium),
  en solo lectura, con un tope de 60k caracteres. `revisar_tras_editar: true` (por defecto no) lo lanza solo tras cada
  edición verificada. Probado en real en un monorepo de prueba: Helium editó, se verificó y Neon encontró 3 problemas ciertos
  (falta test, redondeo `30.000000000000004`, rango del porcentaje). De una revisión externa: Python ya no supone pytest
  (usa `unittest` si el proyecto no declara pytest). Descartado: invalidar la confianza si cambia `.venv`/`uv.lock` (se
  aprueba el proyecto, no su entorno).
- **2026-12-19** — **`batuta confiar` sin `.batuta/` (rama `feat/confiar-sin-batuta`)**: decisión del usuario (opción A).
  Un proyecto sin `.batuta/` se aprueba con el hash especial `sin-archivos`; si luego aparece `.batuta/`, hay que volver a
  aprobar. Sin aprobar, `uv run` y los `.venv` se marcan como bloqueados (`Check.Blocked`): no se ejecutan y la TUI dice
  «sin verificar: usa uv y su .venv; apruébalo con `batuta confiar`». Probado en real en un proyecto con `uv`: bloqueado
  antes de aprobar y `✓ Todo bien (0,7 s)` después.
- **2026-12-19** — **Snyk y revisión con agy (rama `fix/snyk-y-revision-agy`)**. Snyk marcaba XSS en `goldmark` v1.7.13
  (CVE-2026-5160, corregido en v1.7.17; Batuta no usa el renderizador HTML, solo el de terminal de `glamour`): subido a v1.8.8.
  Prueba de principio a fin en un monorepo de prueba (no en LunaWindow, a petición del usuario) con la TUI y Gemini: arregló el
  bug de `web/`, verificó solo `web: npm test`; un cambio en `docs/` salió «sin verificar»; `/deshacer` OK. Revisión de las
  PR #6-#8 con agy (Gemini Carbon High): **6 de 8 puntos ciertos** (falsos: `Claude.Run` sin reglas —usa `RunStream`— y
  abreviaturas de opciones de git —git 2.56 las rechaza—). Arreglados: `.batuta` como enlace simbólico, `batuta confiar` aprueba
  exactamente los bytes mostrados (`trust.Read`/`TrustExact`), no sobrescribir un `trusted.json` ilegible, escapar caracteres
  BiDi/invisibles, resolver enlaces simbólicos al filtrar subproyectos, mensaje correcto en planes. **Pendiente de decidir**:
  `batuta confiar` no funciona sin archivos en `.batuta/`, así que `.venv` nunca se usa en esos proyectos, y `uv run` no pide
  aprobación (sí usa el `.venv` del repo).
- **2026-12-18** — **Modo editar con Claude y monorepos (rama `feat/editar-claude-monorepo`)**. Prueba real con Claude Haiku en un
  repo de prueba: con `acceptEdits` edita bien, pero intenta `go test`, se le deniega dos veces (7 turnos, ~170k tokens de
  caché). Con `--disallowedTools Bash` + las reglas de Batuta: sin denegaciones, 6 turnos, ~129k. Descartado `--allowedTools
  "Bash(go test:*)"` (admite `go test -exec <programa>`). **LunaWindow no es C++/Qt**: es Python (`uv`) en `backend/` y
  `terrain/` + Node en `engine/` y `web/`; Batuta no verificaba nada allí. Ahora detecta subproyectos de primer nivel, verifica
  solo los tocados y usa `uv run --frozen pytest`. Arreglados dos fallos de PR #7 señalados en una revisión externa.
- **2026-12-18** — **Modelos nuevos de agy (rama `feat/modelos-agy`)**: Gemini Flash ya no existe y Batuta fallaba en todo lo
  que iba a Gemini (un modelo inexistente era un error "normal" y paraba la tarea). Probados con una llamada corta Helium,
  Hydrogen, Neon, Carbon y Claude Sonnet 5.5 de agy (todos OK, 2–4 s). Nuevo reparto: Helium para el día a día, Neon para
  revisar y como plan B de Sonnet, Carbon como plan B de Opus, Hydrogen como plan B de Helium; Claude 5.5 de agy desactivado.
  Nuevo `ErrModel` (salta a la siguiente IA), aviso en `batuta providers` de modelos configurados que ya no existen, y
  `config.ShortModel`/`ModelRank` comunes (antes solo entendían `flash-*`).
- **2026-12-18** — **Auditoría de `main` (rama `fix/auditoria-fase5`)**: instalado Go 1.27.4 vía `mise`. Corregidos:
  `cache.Key` ahora separa `ligero`/`normal` e incluye `filepath.Clean(req.WorkDir)` en pasos no ligeros (evita colisiones
  entre repos) y `exec.go`/`autoplan.go` solo usan carpeta temporal si `LightModeOn()`; `/verificar` guarda y limpia
  `m.cancel` (cancelable con `Esc`) y `ctrl+c`/`esc` comprueban `m.cancel != nil` (evita panic en `/deshacer`, `/diff`,
  `/recompilar`); eliminado código muerto en `nodeChecks` y detección de `.venv`/`venv` (Unix y Windows) con bit ejecutable
  en pytest; flujos/planes con pasos `edits: true` ahora sacan foto `gitsafe` (ignorando `.batuta/runs/`), verifican al
  acabar (comprobando `ctx.Err() == nil`) y registran `/diff` y `/deshacer`. Endurecimiento de seguridad: nuevo paquete
  `internal/trust` y comando `batuta confiar [quitar] [-y]` (no carga `.batuta/config.yaml` ni `.batuta/flujos/` sin
  aprobación explícita; invalida la confianza por SHA-256 si cambian; rechaza symlinks y sanea ANSI/`\r` al mostrarlos),
  `verify.DetectTrusted` solo ejecuta `.venv`/`venv` del repo si el proyecto está aprobado, `gitsafe.Take` falla en
  cerrado (no edita sin foto en repos git), `safeSettings` de `agy` endurecido con prefijos literales y `deny` de
  metacaracteres de shell y opciones de git (`--output`, `--ext-diff`, `--textconv`) — verificado en vivo con `agy`
  (`cat hello.txt` permitido, `ls; echo DENY_FAIL` bloqueado) —, SHAs fijados en `.github/workflows/release.yml`, y
  actualizado `golang.org/x/net` v0.38.0 → v0.65.0 (+ `x/sys`, `x/term`, `x/text`) para las alertas de Snyk (solo se
  usa `x/net/html` vía `glamour`/`bluemonday`). Actualizado el estado de PR #5 (mergeada en `0cd1661`).
  **Hallazgo extra**: el `agy` instalado aquí ya no reconoce `gemini-3.8-flash-low` (usa `Gemini Neon/Carbon/Helium/Hydrogen`).
- **2026-11-19** — **Fase 5**: Batuta pasa a centrarse en programar. Modo editar con foto de seguridad (git), `/diff`,
  `/deshacer`, verificación y autocorrección, router por dificultad, `/recompilar`, GoReleaser + `install.sh`. Probado de
  principio a fin con Gemini (arreglar un bug: editó, verificó con `go test`, deshizo). Descubierto que `agy --print` aborta
  si intenta ejecutar comandos (hay que decirle que solo edite). Ver ROADMAP.md.
- **2026-11-19** — Fin del primer chat de trabajo (se continúa en otro). PR #4 abierto, pendiente de visto bueno.
- **2026-11-19** — **Fase 3 mergeada (PR #3).** Fase 4 completa: modo ligero (medido: Claude 33.686 → 3.691 tokens
  por llamada), cuota real de Claude (5 h 48 %, semana 34 % al probar) con parada al 95 % y bloqueo de uso extra,
  `/uso`/`batuta uso`, caché de pasos (2ª ejecución: 0 s, 0 tokens), avisos de tareas caras. Hallazgo: `--bare`
  ignora la suscripción y exige API key → prohibido (test). Ojo: esta propia sesión de Claude Code gasta la misma cuota.
- **2026-11-19** — Fase 3 completada: pasos en paralelo (máx. 3, cancelación si uno falla), CLI `flujos/flujo/plan`,
  guía `docs/flujos.md` con ejemplos `estudiar` y `pros-contras` (validados por test), planificador tolerante a JSON
  imperfecto con un reintento, GIF. Probado con Gemini: paralelo real (2 pasos a la vez, 13 s en total).
- **2026-11-19** — **Fase 2 mergeada (PR #2).** Fase 3, primera mitad: orquestador, flujos memoria/investigar/
  programar, `/plan`, aprobación con cambio de IA, ejecutor secuencial con progreso en vivo. Probado de principio a
  fin con Gemini (memoria en 3 pasos, 134 s, 88k tokens). Lecciones: el paso "leer" exploraba todo el proyecto
  (corregido: limitarse a los adjuntos); el planificador con Flash High tardaba ~160 s (cambiado a Flash Low, 7 s).
- **2026-11-19** — Fase 2 completada: pantalla limpia al entrar, respuestas en vivo (stream-json de claude y agy),
  `/adjuntar` con explorador de carpetas y `/quitar`, GIF de la demo con vhs (solo Gemini).
- **2026-11-19** — Checkpoint aprobado con cambios: caja abajo del todo, menús `/` y `@`, tarjeta con logo.
  Hecha la memoria de conversación (sesiones por IA + contexto perdido + seguimientos + guardado, `/nueva`,
  `/reanudar`, `batuta -c`). Verificado: Opus recuerda vía `--resume`; Gemini sin sesión recibe el contexto y
  acierta. ⚠ Una prueba con la palabra "asignatura" fue a Opus (~92k tokens, mayoría caché): corregido el
  clasificador (hace falta palabra fuerte) y añadida la regla de probar con Gemini.
- **2026-11-19** — **Fase 1 aprobada y mergeada (PR #1).** Empezada la fase 2: TUI básica estilo Claude Code
  (historial en la terminal + zona fija abajo), comandos en español, modo manual/auto, cancelar con Esc.
  Probada en tmux con una llamada real a Gemini Flash. Checkpoint visual en PR borrador.
- **2026-11-19** — Nuevos tipos de tarea: **universidad** (memoria, práctica, TFG… → claude:opus, gana a los demás
  tipos y a "entrada-enorme") y **redactar** (email, informe, documento… → claude:sonnet). Palabras de universidad
  con coincidencia exacta para evitar falsos positivos ("prácticamente", "fuga de memoria").
- **2026-11-19** — Nuevo reparto optimizado: Gemini Flash (low/medium/high según tarea) para todo salvo
  planificar (claude:opus) y programar (claude:sonnet); Claude/GPT-OSS de agy desactivados; `enabled` para reactivar.
- **2026-11-19** — `disabled` acepta modelos concretos. Claude/Opus de agy desactivados en la config de Pablo.
- **2026-11-19** — Añadida la **REGLA Nº 1: nunca APIs de pago**, con bloqueo en código y
  verificación de suscripción. Añadido `batuta quota mark`.
- **2026-11-19** — **Fase 1 terminada** (rama `fase-1-router`, PR pendiente de visto bueno):
  config YAML, router por reglas con explicación, `@override`, fallback por cuota/sesión,
  memoria de cuotas, registro de uso, adjuntos, `route`/`quota`/`config`. Tests de tabla en
  todo. Probado con llamadas reales y fallback simulado (`BATUTA_SIMULATE_QUOTA`).
- **2026-11-19** — Elegido el nombre **Batuta**, aprobado el plan de ataque (PLAN.md)
  y la forma de trabajar (PR por fase + visto bueno).
- **2026-11-19** — Definida la idea, arquitectura y decisiones (Go, Bubble Tea,
  CLIs oficiales). Verificado el formato JSON de `claude` y `agy`. Implementados
  interfaz `Provider`, ejecución segura, adaptadores `claude` y `agy`, comando
  `batuta` mínimo y tests de parseo. Todo probado con llamadas reales.

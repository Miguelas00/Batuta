# ROADMAP — qué hay hecho y por dónde seguir

> Para quien se incorpore al proyecto (tú en otro momento o tu compañero). Léelo junto con
> [CONTEXT_IA.md](CONTEXT_IA.md) (decisiones y datos verificados) y [PLAN.md](PLAN.md) (historia de las fases).
> **Regla Nº 1: nunca APIs de pago**, solo las suscripciones (Claude Pro y Google/Antigravity) con sus CLIs oficiales.

**Visión**: Batuta = un Claude Code + agy combinados y mejorados, **pensado sobre todo para programar**
(proyectos propios como LunaWindow, trabajos de programación), y también para trabajos largos (memorias, informes).

## Hecho ✅

| Fase | Qué | Dónde |
|---|---|---|
| 1 | Router por reglas, config YAML, fallback por cuota, `@ia` para forzar, bloqueo de APIs de pago | `internal/router`, `config`, `runner`, `provider/nopaid.go` |
| 2 | TUI (Bubble Tea) estilo Claude Code, memoria de conversación por IA, menús `/` y `@` | `internal/tui`, `conversation` |
| 3 | Orquestación: flujos YAML, `/plan` automático, aprobación, pasos en paralelo | `internal/orchestrator` |
| 4 | Ahorro: modo ligero, cuota real de Claude, estadísticas, caché, avisos de gasto | `internal/usage`, `cache` |
| Reparto | Avisos de modelos nuevos/retirados de agy, puntuaciones de Artificial Analysis con clave propia (solo en local), plan B de Claude = Neon High → Helium XHigh, cuota agotada de agy por grupo con su hora de renovación | `internal/modelwatch`, `aadata`, `config/modelinfo.go`, `docs/modelos.md` |
| 5 | **Programar**: modo editar, foto de seguridad con git (`/diff`, `/deshacer`), verificación y autocorrección, router por dificultad, `/recompilar`; distribución (GoReleaser + `install.sh`); exploración de `agy acp` | `internal/gitsafe`, `verify`, `tui/edit.go`, `router/level.go`, `.goreleaser.yaml`, `docs/acp.md` |

### Cómo funciona programar (fase 5)
1. En un repo git el **modo editar** viene activado (`editar: auto`); `/editar on|off` lo cambia. Sin git queda apagado.
2. Antes de cada edición se guarda una **foto** del proyecto (árbol de git con índice temporal; no toca tu índice ni tus ramas).
3. La IA edita. Después Batuta enseña los archivos cambiados (+/−) y **verifica** (`go build/vet/test`, `npm test`,
   `cargo test`, `pytest`, `make`… autodetectado o `verificar:` en la config).
4. Si falla, la IA recibe el error y lo **arregla sola** hasta `autocorregir` veces (2); el último intento sube a Sonnet si venía de Gemini.
5. `/diff` enseña el cambio, `/deshacer` vuelve a la foto (también deshace los arreglos automáticos).
6. **Reparto por dificultad** (`internal/router/level.go`): pequeño → Gemini Helium medium; normal → Helium high;
   difícil → Sonnet; enorme (refactor, migrar, arquitectura) → Opus. Todo ajustable en `rules:`.
7. `agy` en modo no interactivo **no puede pedir permiso para ejecutar comandos** (se detiene sin respuesta): por eso a
   Gemini se le dice que solo edite archivos y Batuta compila/prueba por él (`internal/provider/agy/agy.go`, `editRules`).
   Claude edita con `--permission-mode acceptEdits`. **Nunca** `--dangerously-skip-permissions`.

## Próximos pasos (por prioridad)

### A. Programar «increíble» (lo más importante)
- [x] **Pruebas reales con Claude** del modo editar (2026-12-18): edita bien con `acceptEdits`, pero sus comandos se deniegan y pierde turnos.
      Ahora va con `--disallowedTools Bash` + `provider.EditRules` (como agy): ~24 % menos tokens, sin denegaciones.
- [x] ~~Permitir comandos seguros a Claude con `--allowedTools`~~ **Descartado**: el prefijo `Bash(go test:*)` admite cualquier
      opción (`go test -exec <programa>`), y Batuta ya verifica después de editar.
- [x] **Bucle plan → implementar → verificar → revisar** (flujo `programar`, 2026-12-22): Gemini analiza, Claude planifica en modo
      ligero (solo con el análisis), Gemini implementa, Batuta verifica y Gemini corrige en su sesión (el último intento,
      Sonnet); si sigue fallando se para sin revisar. Opción `verify: true` para cualquier flujo. Probado con la CLI falsa.
- [ ] **A vigilar en `programar`** (solo si se nota al usarlo): pasar al paso `revisar` el diff real sin secretos (como `/revisar`)
      en vez de que lea los archivos; e `implementar` con Helium High puede quedarse corto en cambios complejos.
- [x] **Revisión del diff** (`/revisar [foco]`, 2026-12-19): Gemini Neon revisa en solo lectura la última edición (o lo no commiteado);
      `revisar_tras_editar: true` la lanza sola tras cada edición verificada. Probado en real: encontró 3 problemas ciertos.
- [x] **Contexto de proyecto automático**: mapa del repo para Gemini al editar (`mapa_repo`, plan 2).
- [x] **Aprobar/rechazar por archivo** (`/deshacer [archivo…]`, 2026-12-22): restaura solo los archivos pedidos y mantiene el resto de la edición en la pila.
- [x] **Compactar conversaciones largas** (`/compactar`, 2026-12-22): resume en modo ligero y abre sesiones limpias para ahorrar cuota.
- [ ] **Vista de diff mejor** (por archivo, colapsable).
- [x] **Checkpoints con nombre** (`/guardar`, `/volver`) y pila de deshacer persistente (plan 2).
- [x] **Autocommit opcional** tras verificar con éxito (`autocommit: true`), mensaje generado por la IA (plan 2).
- [ ] **Escalado inteligente**: si Gemini falla verificaciones repetidas en la misma sesión, subir la dificultad de las siguientes tareas.
- [ ] Estimador de gasto también para el bucle de autocorrección (ahora solo se limita por intentos).
- [x] Verificación de **monorepos** (2026-12-18): LunaWindow **no es C++/Qt** sino Python (`uv`) + Node en subcarpetas. Batuta
      detecta los subproyectos de primer nivel y verifica **solo los que tocó la IA**; con `uv.lock` usa `uv run --frozen pytest`.
- [ ] C++/Qt (CMake, qmake): sigue sin autodetectarse; definir `verificar:` si algún proyecto lo necesita.

### B. Calidad y robustez
- [ ] Endurecer más frente a repos ajenos (segunda auditoría, fuera de v0.3.2): leer `.batuta/` una sola vez tras aprobarlo y escribir `.batuta/runs` con `os.OpenRoot` (TOCTOU); bloqueo entre dos terminales en `quota.json`/`trusted.json` (`flock`); enseñar el prompt de los pasos que editan antes de aprobar un plan.
- [x] Tests de la TUI para el flujo editar → informe → autocorrección (con la CLI falsa, 2026-12-21).
- [x] Tests de principio a fin con una CLI falsa (`claude`/`agy` simulados): editar, verificar, corregir, deshacer, fallback, planes con caché y proyectos sin aprobar (2026-12-21).
- [x] Texto real de «cuota agotada» de agy (2026-12-19: código 3, «Individual quota reached… Resets in 9h36m»): salta a la siguiente IA y usa esa hora.
- [ ] Texto real de «cuota agotada» de Claude Code (sigue siendo una suposición; Batuta para al 95 % antes de verlo).
- [ ] Sesión de `agy` caducada → mensaje guiado (hoy cae a otra IA).
- [ ] `/deshacer` con archivos binarios grandes o submódulos: revisar.

### C. Distribución (publicada: v0.4.3)
- [x] Primera release (2026-12-20): v0.3.1 publicada por `release.yml`; `install.sh` probado de verdad con `curl`.
- [x] GoReleaser probado en local (`goreleaser release --snapshot --clean`).
- [ ] Windows: `install.ps1` o instrucciones; macOS: notarización/Homebrew tap (opcional).

### D. Rendimiento y más IAs (futuro)
- [ ] **`agy acp`**: medido el 2026-12-20, 1,8 s por llamada frente a 4,5 s de `--print`, mismos tokens. Aparcado: en tareas reales es un 1–10 %. Ver `docs/acp.md`.
- [ ] Cuota de agy: su CLI no da el % (solo la app); Batuta solo sabe que se agotó y cuándo vuelve. Neon, Carbon e Hydrogen
      comparten cuota; Helium tiene otra. Su tamaño **no está medido**: cuando se agotó (2026-12-19) también se gastaba
      desde la app y otras sesiones, así que los ~0,65 M tokens de Batuta no dicen cuánto da la cuota.
- [ ] Nuevas IAs **solo si hay suscripción**: ❌ Codex (sin ChatGPT), ❌ Ollama (el PC no soporta modelos locales), ❌ Gemini CLI (probado, no funciona). Cada adaptador debe pasar `nopaid.go`.

### E. Reparto (2026-12-19)
- [x] Puntuaciones de Artificial Analysis al día, solo en el PC de cada uno (`batuta modelos clave`; docs/modelos.md).
- [x] `/reparto` (2026-12-23): elegir en un menú la IA principal de cada tipo de tarea, y resumen «Quién hizo qué» al acabar.

### G. Plan 2 (2026-12-19)
- [x] Auditoría de seguridad (2026-12-20): 3 PR (críticos, seguridad, fallos y release). Pendiente conocido: el prompt de agy va en un argumento (`--print=`), visible en `/proc` para otros usuarios del equipo; agy no lee el prompt por stdin.
- [x] Poda (2026-12-20): fuera «pregúntale a Gemini» (servidor MCP: apagado, sin probar y con riesgo de mandar secretos) y `batuta ranking` (necesitaba ≥10 ediciones por IA y regla; no iba a sugerir nada).
- [x] Fase 1: Claude sin skills ni MCP por defecto (`claude_extras`), −12k tokens por llamada.
- [x] Fase 2: `agy acp` medido y aparcado (1,8 s frente a 4,5 s por llamada, mismos tokens: no compensa).
- [x] Fase 3: mapa del proyecto para Gemini al editar (`mapa_repo`), −20 % de tokens y tiempo.
- [x] Fase 4: `/guardar`, `/volver`, `/guardados` y `/deshacer` que sobrevive al cerrar Batuta.
- [x] Fase 5: commit automático opcional (`autocommit`), sin push y deshacible.

### F. Trabajos largos (fases 3–4, ya funcionan)
- [ ] Más flujos de ejemplo (`docs/flujos.md`): estudiar, TFG, revisión de código, documentación.
- [ ] Reanudar un plan interrumpido desde el paso que falló (hoy la caché evita repetir pasos hechos).

## Cómo continuar sin perderse
```bash
mise install && go build -o bin/batuta ./cmd/batuta && go test ./...
ln -sfn "$PWD/bin/batuta" ~/.local/bin/batuta     # para escribir `batuta` en cualquier sitio
batuta   # dentro de la TUI: /recompilar tras tocar el código (reinicia con la versión nueva)
```
- Probar sin gastar Claude: `@agy:gemini-helium-low …` y `batuta route "…"`.
- Para probar el modo editar sin riesgo, usa una carpeta de prueba con `git init` (ver tests de `internal/gitsafe`).
- Trabajo por fases: rama + PR por fase, visto bueno antes de seguir; al acabar, actualiza `CONTEXT_IA.md` (estado + bitácora) y este archivo.

# Batuta

**⛔ REGLA Nº 1: NUNCA usar APIs de pago.** Solo las suscripciones que tenemos, vía sus CLIs oficiales. Ver CONTEXT_IA.md.

Orquestador de terminal que dirige varias IAs (Claude Code y Antigravity)
**usando tus suscripciones**, no APIs: cada tarea va a la IA que mejor y más
barato la hace, de forma automática, y siempre puedes forzar la elección.

> Estado: fases 1-5 terminadas y mejoras del reparto (avisos de modelos nuevos, `batuta ranking`, tabla de modelos,
> «pregúntale a Gemini»); pensado sobre todo para **programar**. Siguiente trabajo en [ROADMAP.md](ROADMAP.md).
> Decisiones y datos verificados: [CONTEXT_IA.md](CONTEXT_IA.md) · historia de las fases: [PLAN.md](PLAN.md).

**Quién hace qué (por defecto)**: el día a día (leer, resumir, programar cambios pequeños o normales) → Gemini Helium;
revisar → Gemini Neon; programar difícil y redactar → Claude Sonnet; universidad, planificar y refactors enormes →
Claude Opus. Si Claude no tiene cuota, sus tareas van a Gemini Neon High y, si tampoco, a Gemini Helium XHigh.
Si una IA se queda sin cuota, pasa a la siguiente (en agy, Batuta lee cuándo vuelve). Cámbialo con `batuta config init`.
Inteligencia y velocidad de cada modelo (Artificial Analysis) y por qué el reparto es así: [docs/modelos.md](docs/modelos.md).
Claude usa alias (`opus`, `sonnet`, `haiku`), que siempre apuntan a su último modelo. Si agy saca un modelo nuevo o
retira uno que usan tus reglas, Batuta te avisa al abrirse (lo comprueba como mucho una vez al día), pero no cambia
las reglas solo.

![Demo de Batuta](demos/fase-2.gif)

## Instalación
Necesitas `claude` (Claude Code) y/o `agy` (Antigravity) instalados y con sesión iniciada.

**Compilando** (de momento, la única forma: aún no hay ninguna release publicada):
```bash
mise install                                     # instala la versión de Go del proyecto (https://mise.jdx.dev)
go build -o bin/batuta ./cmd/batuta
ln -sfn "$PWD/bin/batuta" ~/.local/bin/batuta    # para escribir `batuta` en cualquier carpeta
```

**Con el instalador** (cuando haya una release): descarga el binario, verifica su suma SHA-256 y lo deja en `~/.local/bin`.
Linux y macOS; en Windows, el `.zip` de la página de Releases.
```bash
curl -fsSL https://raw.githubusercontent.com/Miguelas00/FusionIA/main/install.sh | sh
```

## Uso
```bash
./bin/batuta                                         # interfaz interactiva (estilo Claude Code)
./bin/batuta "Planifica la migración a Postgres"     # el router elige (→ claude:opus)
./bin/batuta "Resume esto" -f informe.md             # (→ agy:gemini-helium-medium)
./bin/batuta "@claude:haiku traduce: hola"           # forzar IA y modelo
./bin/batuta route "Revisa este código"              # ver la decisión sin gastar cuota
./bin/batuta providers                               # CLIs y modelos; marca los nuevos y avisa de los que ya no existen
./bin/batuta ranking                                 # qué IA funciona mejor en cada regla según tu uso real
./bin/batuta quota | uso | config [init]
./bin/batuta flujos | flujo <nombre> "…" | plan "…"    # trabajos de varios pasos (abajo)
./bin/batuta confiar                                 # aprobar este proyecto (ver «Seguridad»)
```

En la interfaz, escribe `/` para ver los comandos: `/usar` y `@` (elegir IA; los modelos salen ordenados por
inteligencia), `/modelos`, `/ruta`, `/uso`, `/ranking`, `/cuota`, `/adjuntar`, `/nueva`, `/reanudar`, `/plan`, `/flujo`,
`/diff`, `/deshacer`, `/verificar`, `/revisar`… y `Esc` cancela lo que esté en marcha.

### Trabajos de varios pasos (fase 3)
```bash
./bin/batuta flujos                                          # memoria, investigar, programar…
./bin/batuta flujo memoria -f enunciado.pdf "Práctica 3"     # Gemini lee → Opus redacta → Gemini revisa
./bin/batuta plan "Investiga X y escríbeme un informe"       # Batuta divide la tarea en pasos
```
En la interfaz: `/flujo memoria …` o `/plan …`, revisas el plan (←→ cambia la IA de un paso) y Enter.
Puedes crear tus propios flujos: ver [docs/flujos.md](docs/flujos.md).

![Demo de la fase 3](demos/fase-3.gif)

### Programar (fase 5)
Dentro de un repo git, Batuta edita tu código y te protege:
```text
› arregla el bug de la función Suma, el test falla      (→ Gemini Helium: cambio normal)
  ✏ Cambios: 1 archivo +1 −1
  ✓ Verificado (go test ./... · 200ms)
```
- Antes de cada edición se guarda una **foto** con git: `/diff` enseña el cambio y `/deshacer` vuelve atrás.
- Después, Batuta **verifica**: `go build/vet/test`, `npm test`, `cargo test`, `pytest` o `unittest` (con `uv` si hay
  `uv.lock`), `make`… En **monorepos** (p.ej. `backend/` en Python y `web/` en Node) verifica solo los subproyectos que
  tocó la IA. Si falla, la IA recibe el error y lo arregla sola (hasta 2 veces).
- `/revisar [en qué fijarse]`: Gemini Neon revisa la última edición (o lo no commiteado) sin poder editar.
  Con `revisar_tras_editar: true` lo hace solo tras cada edición verificada.
- Las IAs editan pero **no ejecutan comandos** (Claude va sin terminal): compila y prueba Batuta.
- Otros comandos: `/editar on|off`, `/verificar`, `/recompilar` (recompila Batuta y se reinicia).
- Se configura con `verificar:`, `autocorregir:`, `editar:` y `revisar_tras_editar:`.

### Ahorro (fase 4)
```bash
./bin/batuta uso          # cuánto has gastado por IA, modelo, tipo y día
./bin/batuta quota        # cuota de Claude: límite de 5 h y semanal, y cuándo se renuevan
```
- ⚡ **Modo ligero**: las tareas de solo texto van sin herramientas (Claude: ~34k → ~4k tokens por llamada).
- Batuta **deja de usar Claude al 95 %** de cualquiera de sus límites y pasa a Gemini.
- ♻ **Caché**: relanzar un plan reutiliza los pasos ya hechos.
- ⚠ Si una tarea de Claude va a gastar mucho, **pregunta antes** (o te deja hacerla con Gemini).
- 🏆 `batuta ranking` / `/ranking`: qué IA funciona mejor en cada regla según tus ediciones verificadas; con
  datos suficientes sugiere cambios (nunca los aplica solo).
- Cuotas de agy: Gemini Neon, Carbon e Hydrogen comparten una cuota que se agota antes de lo que parece; Helium va
  aparte. Si se agota, Batuta pasa a otra IA hasta la hora de renovación que da agy.

### «Pregúntale a Gemini» (opcional)
Con `gemini_para_claude: true` en tu config, Claude recibe la herramienta `preguntar_a_gemini`: a mitad de su tarea
puede pedirle a Gemini que lea archivos o carpetas grandes del proyecto (documentación, logs…) y le responda solo lo
que necesita. Gemini va en solo lectura, solo con archivos de dentro del proyecto y como mucho
`gemini_para_claude_max` consultas por tarea (3). Va desactivado porque cada consulta añade turnos a Claude (más
tokens de Claude) además de la llamada a Gemini. Si Gemini no tiene cuota, Claude sigue por su cuenta.

Las reglas se cambian con `batuta config init` (crea `~/.config/batuta/config.yaml`)
o con `.batuta/config.yaml` dentro de un proyecto.

## Seguridad
- **Nunca APIs de pago**: a las CLIs no les llega ninguna clave de API y Claude solo se usa con la sesión de la suscripción.
- **Proyectos de confianza**: un repositorio puede traer `.batuta/config.yaml` (con comandos en `verificar:`) o flujos
  en `.batuta/flujos/`. Batuta **no los carga** hasta que los apruebas con `batuta confiar`, que te los enseña antes.
  Lo mismo para usar el `.venv` del proyecto o `uv` al verificar. Si `.batuta/` cambia (p.ej. tras un `git pull`),
  hay que volver a aprobarlo. `batuta confiar quitar` revoca la aprobación.

# Batuta

[![Release](https://img.shields.io/github/v/release/Miguelas00/Batuta)](https://github.com/Miguelas00/Batuta/releases/latest)

**⛔ REGLA Nº 1: NUNCA usar APIs de pago.** Solo las suscripciones que tenemos, vía sus CLIs oficiales. Ver
[CONTEXT_IA.md](CONTEXT_IA.md).

Batuta es un orquestador de terminal que dirige varias IAs —**Claude Code** y **Antigravity** (`agy`, con Gemini)—
**usando tus suscripciones**, no APIs de pago por token. Cada tarea va a la IA que mejor y más barato la hace, de forma
automática, y siempre puedes elegir tú. Está pensado sobre todo para **programar**, y también para trabajos largos
(memorias, informes).

- **Reparte solo**: decide con reglas (sin gastar nada) qué IA hace cada cosa, y si una se queda sin cuota pasa a la siguiente.
- **Programa con red de seguridad**: foto con git antes de editar, compila y pasa los tests después, la IA corrige sus
  fallos sola y `/deshacer` vuelve atrás.
- **Ahorra cuota**: modo ligero, caché, avisos de tareas caras y deja de usar Claude antes de llegar a su límite.
- **Trabajos de varios pasos**: Gemini lee el material, Claude redacta o planifica, Gemini implementa o revisa.

## Instalación

Necesitas `claude` (Claude Code) y/o `agy` (Antigravity) instalados y con sesión iniciada.

En Linux y macOS, con una sola orden (descarga el binario de la
[última release](https://github.com/Miguelas00/Batuta/releases/latest) y comprueba su SHA-256):

```bash
curl -fsSL https://raw.githubusercontent.com/Miguelas00/Batuta/main/install.sh | sh
```

En Windows, descarga el `.zip` de la [última release](https://github.com/Miguelas00/Batuta/releases/latest) y pon
`batuta.exe` en una carpeta de tu PATH (aún no hay instalador).

Si tienes Go, también vale `go install github.com/Miguelas00/Batuta/cmd/batuta@latest` (queda en `~/go/bin`). Para
actualizar, repite la misma orden.

Para desarrollar, desde el código:

```bash
git clone https://github.com/Miguelas00/Batuta.git && cd Batuta
mise install                                     # instala la versión de Go del proyecto (https://mise.jdx.dev)
go build -o bin/batuta ./cmd/batuta
ln -sfn "$PWD/bin/batuta" ~/.local/bin/batuta    # para escribir `batuta` en cualquier carpeta
```

Después, `batuta providers` comprueba que ve `claude` y `agy` y sus modelos.

## Primeros pasos

```bash
cd mi-proyecto
batuta                       # abre la interfaz (estilo Claude Code); `batuta -c` continúa la última conversación
```

Escribe lo que necesites y Batuta elige la IA. Dentro de un repositorio git puede editar tu código (ver
[Programar](#programar)). En cada proyecto tuyo, ejecuta una vez `batuta confiar`: sin aprobarlo, Batuta no compila
ni pasa los tests tras editar (ver [Seguridad](#seguridad)).

## Quién hace qué

| Tarea | IA | Si no tiene cuota |
|---|---|---|
| Día a día: leer, resumir, preguntas, cambios de código pequeños o normales | Gemini Helium | Gemini Hydrogen o Neon, Claude |
| Revisar código | Gemini Neon Medium | Gemini Helium, Claude Sonnet |
| Programar difícil y redactar | Claude Sonnet | Gemini Neon High → Gemini Helium XHigh |
| Universidad, planificar y refactors enormes | Claude Opus | Gemini Neon High → Gemini Helium XHigh |

- La decisión sale de reglas (palabras clave, dificultad y tamaño de la tarea): **decidir no gasta cuota**.
  `batuta route "…"` enseña qué elegiría y por qué.
- Para elegir tú: `@claude`, `@claude:opus` o `@agy:gemini-4-neon-high` al principio del mensaje.
- Claude usa alias (`opus`, `sonnet`, `haiku`), que siempre apuntan a su último modelo. Si agy saca un modelo nuevo o
  retira uno que usan tus reglas, Batuta te avisa al abrirse, pero nunca cambia las reglas solo.
- Para qué se usa cada modelo y por qué el reparto es así: [docs/modelos.md](docs/modelos.md).
- **Puntuaciones en los menús** (opcional): con una clave gratuita de [Artificial Analysis](https://artificialanalysis.ai),
  `batuta modelos clave` descarga la inteligencia y la velocidad de cada modelo, y Batuta las actualiza sola una vez por
  semana al abrir la interfaz. Se guardan solo en tu PC y no cambian el reparto. No es una API de pago ni llama a ninguna IA.

## Uso

### En la interfaz
Escribe `/` para ver los comandos y `@` para elegir IA. `Esc` cancela lo que esté en marcha.

| Comando | Para qué |
|---|---|
| `/usar <ia>` · `/auto` | fijar una IA para toda la conversación · volver a que elija Batuta |
| `/reparto` | elegir con las flechas la IA principal de cada tipo de tarea (se guarda para siempre) |
| `/modelos` · `/ruta <texto>` | IAs y modelos disponibles (con sus puntuaciones, si las has activado) · qué IA elegiría |
| `/nueva` · `/reanudar` · `/limpiar` | conversación nueva · retomar una anterior · limpiar la pantalla |
| `/compactar` | resumir una conversación larga y seguir en sesiones limpias, para ahorrar cuota |
| `/adjuntar <archivo>` · `/quitar` | adjuntar archivos al próximo mensaje (la IA los lee del disco) |
| `/plan <tarea>` · `/flujo <nombre> <tarea>` | trabajos de varios pasos |
| `/editar on\|off` · `/diff` · `/deshacer [archivo…]` | modo editar · ver el último cambio · deshacerlo (entero o solo esos archivos) |
| `/guardar [nombre]` · `/volver <nombre>` · `/guardados` | guardar el estado del proyecto · volver a él · ver los guardados |
| `/verificar` · `/revisar [en qué fijarse]` | compilar y pasar los tests · que Gemini revise el último cambio |
| `/uso` · `/cuota` | gasto por IA · estado de las cuotas |
| `/recompilar` · `/ayuda` · `/salir` | recompilar Batuta y reiniciarlo · ayuda · salir |

### Desde la línea de comandos
```bash
batuta "Planifica la migración a Postgres"     # el router elige (→ Claude Opus)
batuta "Resume esto" -f informe.md             # con adjuntos (→ Gemini Helium)
batuta "@claude:haiku traduce: hola"           # eligiendo IA y modelo
batuta route "Revisa este código"              # qué IA elegiría, sin gastar nada
batuta providers                               # CLIs y modelos (marca los nuevos y avisa de los retirados)
batuta modelos [clave [quitar]]                # actualizar ya las puntuaciones · guardar o borrar la clave
batuta uso [-dias 7]                           # gasto por IA, modelo, tipo y día
batuta quota [mark <ia> 5h | reset [<ia>]]     # cuotas
batuta config [init]                           # ver las reglas que se usan · crear tu configuración
batuta confiar [quitar]                        # aprobar un proyecto (ver «Seguridad»)
batuta flujos | flujo <nombre> "…" | plan "…"  # trabajos de varios pasos
```

## Programar

Dentro de un repositorio git, el modo editar viene activado:

```text
› arregla el bug de la función Suma, el test falla      (→ Gemini Helium: cambio normal)
  ✏ Cambios: 1 archivo +1 −1
  ✓ Verificado (go test ./... · 200ms)
```

- Antes de cada edición se guarda una **foto** con git (sin tocar tus ramas ni tu índice): `/diff` enseña el cambio y
  `/deshacer` vuelve atrás, también después de cerrar y abrir Batuta (las últimas 20 ediciones). Antes de deshacer se
  guarda el estado actual, por si habías cambiado algo a mano.
- `/guardar [nombre]` guarda el proyecto tal como está, sin hacer commit, y `/volver <nombre>` lo recupera cuando
  quieras (`/deshacer` lo revierte). Las fotos van en referencias propias de git (`refs/batuta/`): no son ramas, no salen
  en `git branch` ni se suben con `git push`.
- Después, Batuta **verifica**: `go build/vet/test`, `npm test`, `cargo test`, `pytest` o `unittest` (con `uv` si hay
  `uv.lock`), `make`… En **monorepos** (p.ej. `backend/` en Python y `web/` en Node) verifica solo los subproyectos que
  tocó la IA. Si falla, la IA recibe el error y lo arregla sola (hasta 2 veces; el último intento sube a Claude Sonnet).
- Las IAs editan pero **no ejecutan comandos** (Claude va sin terminal): compila y prueba Batuta.
- `/revisar` manda el último cambio a Gemini Neon para que busque fallos, sin poder editar. Con
  `revisar_tras_editar: true` lo hace solo tras cada edición verificada.
- **Commit automático** (opcional, `autocommit: true`): tras cada edición que pasa la verificación, Batuta hace un commit
  con solo los archivos que cambió la IA y un mensaje escrito por Gemini Helium Low. Nunca hace push, no mezcla lo que
  tengas en el índice, no lo hace si esos archivos ya tenían cambios tuyos, y `/deshacer` quita también el commit.

## Trabajos de varios pasos

```bash
batuta flujos                                          # memoria, investigar, programar…
batuta flujo memoria -f enunciado.pdf "Práctica 3"     # Gemini lee → Claude Opus redacta → Gemini revisa
batuta flujo programar "Añade un modo oscuro"          # Gemini analiza → Claude planifica → Gemini implementa y revisa
batuta plan "Investiga X y escríbeme un informe"       # Batuta divide la tarea en pasos
```

Antes de empezar ves el plan con la IA de cada paso y lo que va a gastar (←→ cambia la IA de un paso, Enter lo lanza).
Los pasos independientes van en paralelo, y la IA cara nunca recibe el material completo, solo el resumen del paso
anterior. En la interfaz, `/flujo programar` además compila y pasa los tests tras implementar, y Gemini corrige lo que
falle (el último intento, Sonnet); con `batuta flujo` desde la línea de comandos no se verifica. Puedes crear tus propios flujos: [docs/flujos.md](docs/flujos.md).

## Ahorro y cuotas

- ⚡ **Modo ligero**: las tareas de solo texto van sin herramientas (Claude: ~34k → ~4k tokens por llamada).
- 🗺 **Mapa del proyecto**: al empezar una edición, Gemini recibe la lista de archivos de código con sus funciones
  públicas (máx. ~3k tokens) y va directo a lo que necesita: ~20 % menos tokens y tiempo.
- **Claude sin extras**: por defecto se llama a Claude sin tus skills, comandos ni conectores MCP (CLAUDE.md sí), que
  si no se cargan en cada llamada: ~12k tokens menos por llamada con el mismo modelo. Con `claude_extras: todo` (p.ej.
  en el `.batuta/config.yaml` de un proyecto) se cargan como en Claude Code normal.
- **Cuota de Claude**: Batuta lee el uso real de tu suscripción (límite de 5 h y semanal) y deja de usar Claude al 95 %.
- **Cuota de agy**: Gemini Neon, Carbon e Hydrogen comparten una cuota y Helium tiene
  otra. Si una se agota, Batuta pasa a otra IA hasta la hora de renovación que indica agy.
- ♻ **Caché**: relanzar un plan reutiliza los pasos ya hechos (24 h), salvo los que leen el proyecto si el código ha cambiado.
- ⚠ Si una tarea de Claude va a gastar mucho, **pregunta antes** (o te deja hacerla con Gemini).
- `batuta uso` enseña cuánto has gastado por IA, modelo, tipo de tarea y día.

## Configuración

Para cambiar solo qué IA hace cada tipo de tarea, usa `/reparto`: lo guarda en `~/.config/batuta/reparto.yaml` y mantiene
los planes B. Tiene prioridad sobre tu `config.yaml`, pero no sobre las reglas de un proyecto aprobado.

`batuta config init` crea `~/.config/batuta/config.yaml`; un proyecto puede tener su propio `.batuta/config.yaml`.
`batuta config` enseña qué archivos se han cargado y las reglas que se usan. Todas las opciones, con su explicación,
están en [internal/config/defaults.yaml](internal/config/defaults.yaml):

| Opción | Por defecto | Qué hace |
|---|---|---|
| `rules`, `default` | ver defaults.yaml | qué IA hace cada tipo de tarea, y en qué orden si no hay cuota |
| `disabled` / `enabled` | Claude de agy desactivado | quitar o reactivar IAs o modelos concretos |
| `editar` | `auto` | modo editar: `auto` (solo en repos git), `si` o `no` |
| `verificar` | se detecta | comandos para comprobar que el código funciona |
| `autocorregir` | `2` | intentos para que la IA arregle sola un fallo de verificación |
| `revisar_tras_editar` | `false` | revisar sola cada edición verificada |
| `modo_ligero` | `true` | tareas de solo texto sin herramientas |
| `autocommit` | `false` | commit automático de cada edición verificada (sin push) |
| `autocommit_mensaje` | `ia` | `ia`: mensaje escrito por Gemini (~16k tokens); `simple`: «Batuta: <petición>», gratis |
| `mapa_repo` | `true` | pasar a Gemini el mapa del proyecto al empezar una edición |
| `claude_extras` | `minimo` | `minimo`: Claude sin tus skills ni MCP (~12k tokens menos por llamada); `todo`: con ellos |
| `parar_al` | `95` | % de la cuota de Claude a partir del cual deja de usarlo |
| `aviso_tokens` | `100000` | preguntar antes de una tarea de Claude más cara que esto |
| `cache_horas` | `24` | cuánto se guardan los pasos de los planes |

## Seguridad

- **Nunca APIs de pago**: a las CLIs no les llega ninguna clave de API, y Claude solo se usa con la sesión de la
  suscripción (si detecta otra cosa, lo bloquea).
- **Solo CLIs oficiales**, en tu equipo y con tu sesión: nada de tokens extraídos ni servidores intermedios.
- **Archivos con claves**: `-f` y `/adjuntar` rechazan los que tienen pinta de secretos (`.env`, `*.pem`, `*.key`, `id_rsa`,
  `credentials*.json`, `~/.ssh/`…), porque la IA es otro proveedor. Si de verdad quieres mandarlo: `-secretos` o
  `/adjuntar!`. Ojo: si le pides a la IA que lea un archivo por su cuenta, eso ya depende de la CLI.
- **Proyectos de confianza**: verificar ejecuta código del propio repositorio (`make`, los scripts de `npm test`,
  `build.rs`, `conftest.py`, los tests…). Por eso, en un proyecto sin aprobar Batuta **no ejecuta nada**: enseña qué
  comandos usaría y te pide `batuta confiar`, que te los muestra antes de aprobar. Lo mismo para `.batuta/config.yaml`
  (con comandos en `verificar:`), los flujos de `.batuta/flujos/` y el `.venv` o `uv` del proyecto. Si `.batuta/` cambia (p.ej. tras un `git pull`), hay
  que volver a aprobarlo. `batuta confiar quitar` revoca la aprobación.
- **Hooks y servidores de un repo**: si trae `.agents/` o `.agent/` con hooks, MCP o plugins, o programas en `.git/config` (filtros, hooks…),
  Batuta no llama a `agy` ni saca fotos con git hasta que lo apruebes (`agy` los ejecutaría sin preguntar). Claude va
  sin los ajustes del proyecto. Tampoco hay commit automático en un proyecto sin aprobar. Si esos archivos cambian, hay que volver a aprobarlo.
- **Las IAs no ejecutan comandos**: Claude va sin terminal y Gemini sin ningún comando permitido; los pasos que no editan
  van en solo lectura. En un proyecto sin aprobar, Claude no carga su `.claude/settings.json` ni su `.mcp.json`.
- `/revisar` y el commit automático nunca mandan a la IA ni commitean archivos con pinta de claves.
- Los procesos se lanzan sin shell, con límites de tiempo y de salida.

## Más documentación

- [ROADMAP.md](ROADMAP.md): qué está hecho y por dónde seguir.
- [CONTEXT_IA.md](CONTEXT_IA.md): decisiones, datos verificados de las CLIs y bitácora.
- [docs/modelos.md](docs/modelos.md): para qué se usa cada modelo, pruebas del reparto y puntuaciones en los menús.
- [docs/flujos.md](docs/flujos.md): cómo crear flujos propios.
- [PLAN.md](PLAN.md): el plan original por fases (histórico).

Para desarrollar: `mise install && go test ./...`; en la interfaz, `/recompilar` reinicia Batuta con tus cambios.

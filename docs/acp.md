# Exploración de `agy acp` (2026-11-19)

`agy acp` arranca un servidor **Agent Client Protocol** (JSON-RPC por stdin/stdout, un mensaje por línea).
> Medido con Gemini Flash, que ya no existe (2026-12-18): habría que repetirlo con Helium antes de implementarlo.

Probado con `gemini-3.8-flash-high`, agy 1.5.12, dos prompts seguidos en la misma sesión:

| | `agy --print` (actual) | `agy acp` (proceso persistente) |
|---|---|---|
| Arranque | cada llamada | una vez (`initialize` 0,1 s) |
| Latencia por mensaje | ~25 s (flash-low) | **~2–3 s** |
| Tokens por mensaje | ~10k | 1.º: 9,2k · 2.º: 9,4k, pero **7,2k eran caché** (solo 2,1k nuevos) |

Flujo: `initialize` → `session/new {cwd, mcpServers:[]}` → `session/prompt {sessionId, prompt:[{type:text,text}]}`.
La respuesta llega en notificaciones `session/update` (`agent_message_chunk`, `usage_update`…) y el
`result` final trae `stopReason` y `usage`. Soporta `session/load`/`resume`, modelos (`availableModels`) y modos.

**Conclusión**: el ahorro en tokens es pequeño (ya hay caché), pero la **latencia baja ~10×**. Implementarlo
exige mantener un proceso vivo por conversación, gestionar permisos de herramientas (`session/request_permission`),
cancelación y reinicios. **No se implementa en la fase 5**; queda como mejora futura de la TUI (respuestas casi instantáneas
con Gemini). Prueba reproducible: ver el script descrito arriba (cuatro mensajes JSON-RPC).

## Medida nueva (2026-12-20)

Con Gemini Helium Low y «Responde solo: ok»: `agy --print` 4,5 s por llamada (18,1k tokens); `agy acp` 1,8 s por
llamada con el proceso abierto (17–17,5k tokens) y 1,3 s de arranque. `--print` ya no tarda 25 s, así que la ganancia
es de ~2,7 s por llamada y sin ahorro de tokens. **Aparcado**: no compensa el proceso vivo ni la gestión de permisos.

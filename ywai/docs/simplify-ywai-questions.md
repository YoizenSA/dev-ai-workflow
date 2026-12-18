# Simplificar ywai — dudas a resolver

Fecha: 2026-12-17. Rama: `feat/simplify-ywai` (desde `main`, sin push).
Fuente de uso: `~/.local/share/opencode/opencode.db` de esta máquina.
Alcance del dato: local. No hay flota alcanzable (tabla `machine` vacía, sin
endpoint de flota en el repo). Si la flota existe en TokenBank, hay que darme
la URL para repetir el gate.

Cómo responder: completá la hoja de respuestas de abajo. Con eso arranco.

---

## Hoja de respuestas

```
Q1  (role agents)            =
Q2  (UI)                     =
Q3  (setup + URL)            =
Q4  (Claude Code + TokenBank)=
Q5  (MCPs)                   =
Q6  (archivo MCP Claude)     =
Q7  (cleanup)                =
Q8  (compat de comandos)     =
Q9  (doctor + prompt-audit)  =
Q10 (config)                 =
Q11 (pi/omp)                 =
Q12 (uninstall)              =
Q13 (beta + PRs)             =
Q14 (docs)                   =
```

---

## 1. Gate de uso: qué dicen los datos

Ventana principal: últimos 30 días (2026-11-17 → 2026-12-17), tabla
`session_v2`. El detalle de herramientas usa `session_part`, que solo tiene
datos desde 2026-11-27. El histórico (2026-02-25 → 2026-09-09) sale de las
tablas viejas `session`/`part`.

### Agentes (sesiones)

| Agente | Últimos 30 d | Último uso | Veredicto |
|---|---:|---|---|
| `general` (nativo) | 59 | 2026-12-17 | activo |
| `explore` (nativo) | 8 | 2026-12-11 | activo |
| `build` (nativo) | 8 | 2026-12-17 | activo |
| `orchestrator` (ywai) | 7 | 2026-12-03 | **activo** |
| `reviewer` (ywai) | 4 | 2026-12-15 | **activo** |
| `dev` (ywai) | 1 | 2026-12-17 | activo (esta sesión) |
| `finder` (ywai) | 0 | 2026-10-14 | inactivo |
| `qa` (ywai) | 0 | 2026-10-19 | inactivo |
| `ask` (ywai) | 0 | 2026-10-14 | inactivo |
| `architect` (ywai) | 0 | 2026-09-22 | inactivo |
| `devops` (ywai) | 0 | 2026-09-16 | inactivo |
| Agentes de workflows (`ship-*`, `planning-*`, `qa-*`, `goal-*`, `patrol-*`) | 0 | 2026-09-16 | inactivo |

`orchestrator.md` y `reviewer.md` en `~/.config/opencode/agents/` coinciden con
los perfiles core de ywai (instalados 2026-11-03). Las sesiones de `reviewer`
son reviews ciegas reales de PRs (por ejemplo, "Review BDD piece parity vs
classic" y "Blind review chat pieces A/B").

### Skills

73 cargas en 3 semanas, 17 skills distintas. Top: `ado` 17, `trail` 15,
`cognitive-doc-design` 14, `playwright-e2e-testing` 4, `gherkin-bdd` 4,
`testing-expert` 3, `diagnosing-bugs` 3. **El catálogo de skills está en uso
activo.**

### MCPs y plugins

- En los últimos 3 semanas: **0 llamadas a herramientas MCP**. Todas las
  llamadas fueron a tools nativas (`shell`, `read`, `grep`, `edit`, `execute`,
  `glob`, `subagent`, `write`, `skill`, `webfetch`).
- Histórico (hasta 2026-09-09): `codegraph` 3048, `delegation_*` 2059,
  `engram` 1668, `chrome-devtools` 763, `ywai-kanban` 779, `ado` 219,
  `playwright` 139, `context7` 87, `graft` 58, `jam` 27, `advisor` 4.
- `advisor`: última llamada 2026-07-25. No medible como "auto-review", pero
  sin señales en 5 meses.
- `background-agents` (`delegate`/`delegation_*`): última 2026-08-13.
- `jev-*`: 0 llamadas. `tui-logo`: no medible. `compact-tokens`: no medible.

### Consecuencia del gate

El brief dice: "If something slated for removal is clearly in active use, stop
and report it instead of deleting it."

**`orchestrator` y `reviewer` están en uso activo.** Todo lo demás de la lista
de remoción (grupos, profile, env, session, eval, advisor, compact-tokens,
workflows, otros role agents) no muestra uso en las últimas semanas. Por eso el
refactor queda bloqueado solo por Q1.

---

## 2. Preguntas

### Q1 (BLOQUEANTE). ¿Qué hago con `orchestrator` y `reviewer`?

El brief pide borrar los role agents. Los datos muestran que `reviewer` se usó
hace 2 días y `orchestrator` hace 2 semanas.

- **A. Cumplir el brief al pie**: borrar todos los role agents, incluidos
  `orchestrator` y `reviewer`. Cambia tu flujo de reviews ciegas.
- **B. Recomendada**: borrar `orchestrator` y toda la estructura forzada
  (`default_agent`, delegations, grupos), y **conservar `reviewer`** como
  agente opcional, sin default. `reviewer` no es el anti-patrón del blog: lo
  invocás a propósito, no es delegación obligatoria.
- **C. Conservar ambos** (`orchestrator` y `reviewer`), y sacar solo la
  estructura forzada: sin `default_agent=orchestrator`, sin delegations, sin
  grupos.
- **D. Pausar el refactor** hasta definir otra cosa.

Recomendación: **B**. Si elegís A, confirmame que aceptás perder el flujo de
blind review con `reviewer`.

---

### Q2. ¿Qué hago con la UI y el backend de control (~15k líneas)?

Hoy: `control` 8.853 líneas, `configapi` 3.773, `toolsapi` 2.427, más
`workflows` 2.892 y `evals` 1.604. El brief pide un `ui` mínimo (key, MCPs,
skills) y borrar workflows/evals.

- **A. Recomendada**: borrar `control`, `configapi`, `toolsapi`, `workflows`,
  `evals` y `missions`; escribir un servidor mínimo nuevo para `ywai ui`
  (3 paneles, sin autostart, foreground).
- **B. Recortar lo existente**: conservar `control` y borrar solo los módulos
  no usados. Menos trabajo inicial, pero arrastra 8k+ líneas.
- **C. Sin UI web**: `ui` no existe; `setup` y `doctor` alcanzan. (Contradice
  el brief, que pide `ui`.)

Recomendación: **A**. La UI mínima se puede apoyar en los paquetes que quedan
(`config`, `skills`, `mcp`, `tokenbank`) y no necesita el backend actual.

---

### Q3. `ywai setup`: URL de TokenBank y UX de la key

Hoy `ywai tokenbank setup` exige `--url` y `--key` (commands.go:1084). El
objetivo es "pegás la key y listo".

- **URL**: ¿hay un default fijo (por ejemplo, la instancia interna) o se
  pregunta siempre? Si hay default, pasámelo.
- **Key**: prompt oculto en terminal; `--key`/`--url` y variables de entorno
  para CI.
- **Persistencia**: `~/.ywai/config.yaml` con permisos `0600` (comportamiento
  actual). ¿OK guardar la key en texto plano ahí, o preferís un archivo aparte
  `~/.ywai/tokenbank.key` con `0600`?

Recomendación: URL con default + prompt editable; key oculta; flags para
no-interactivo; un solo `config.yaml` `0600` (lo que ya hace).

---

### Q4. Claude Code + TokenBank: hoy no existe

El objetivo dice "working OpenCode and Claude Code ... and the TokenBank
provider". Pero `tokenbank.ConfigureAll` solo escribe `opencode`, `pi` y `omp`
(internal/tokenbank/configure.go:530). La API de TokenBank solo expone
`target=opencode|pi|copilot` (repo TokenBank, `src/api/setup.ts:310`).

- **A. Recomendada**: `setup` escribe en Claude Code las variables de entorno
  (`ANTHROPIC_BASE_URL`, `ANTHROPIC_AUTH_TOKEN` o `ANTHROPIC_API_KEY`) apuntando
  al endpoint Anthropic-native de TokenBank, con un modelo elegido. Necesito
  que confirmes la URL exacta y el esquema de auth.
- **B. Agregar `target=claude-code` a TokenBank** (otro repo) y que `setup` lo
  consuma cuando exista. Fuera de alcance por ahora.
- **C. Claude Code sin TokenBank**: solo skills + MCPs; mantiene su auth propia.

Recomendación: **A**, con la URL y el esquema que me pases. Si no hay endpoint
Anthropic-native estable, **C** y lo dejamos documentado.

---

### Q5. ¿Qué MCPs son default y cuáles opt-in?

El brief deja como default `engram`, `trail` y `context7`, y como opt-in
`grafana`, `jam` y "un browser".

- **Browser**: ¿`chrome-devtools` (763 llamadas históricas), `playwright`
  (139) o el `browse` nativo de OpenCode? Recomendación: **chrome-devtools**
  como único browser MCP.
- ¿Mantengo la instalación de los CLIs `ado` y `trail` en `setup`? Las skills
  `ado` (17 cargas) y `trail` (15) los necesitan. Recomendación: sí,
  non-fatal.
- ¿`microsoft-learn` y `meta-devtools` desaparecen? Hoy están en el manifest.
  Recomendación: sí, fuera; si alguien los quiere, `mcp add`.

---

### Q6. Claude Code MCPs en un solo archivo (bug confirmado)

Los docs oficiales de Claude Code dicen que los MCPs user-scope viven en
`~/.claude.json` (top-level `mcpServers`), y que `settings.json` **no** tiene
un campo `mcpServers` (solo `managedMcpServers` para managed settings).

Hoy ywai escribe `engram` en `~/.claude.json` (internal/mcp/agent_config.go:46)
y `trail`/`grafana`/`chrome-devtools` en `~/.claude/settings.json`
(internal/plugins/mcp.go:72, con el path de internal/agent/agent.go:304). En
esta máquina hay duplicados: `chrome-devtools` y `grafana` están en los dos
archivos.

- **A. Recomendada**: escribir todo en `~/.claude.json`; migrar/borrar las
  entradas que ywai escribió en `settings.json`; no tocar `settings.json` para
  MCPs nunca más.
- **B. Todo en `settings.json`**: contradice los docs; no lo recomiendo.

Recomendación: **A**. Es un fix independiente del resto y se puede mergear
primero.

---

### Q7. Cleanup de la transición: ¿qué puede borrar ywai?

El release de transición debe limpiar lo que instalaron versiones viejas, sin
pasos manuales. Necesito el criterio de propiedad.

Mi propuesta:
- **Agentes**: borrar solo nombres conocidos de ywai (`orchestrator`, `ask`,
  `dev`, `qa`, `advisor`, `reviewer`, `devops`, `finder`, `planning`) y solo si
  el archivo coincide con el template de ywai o está listado en
  `~/.config/opencode/agents/.ywai-groups.json`. Nunca tocar un `.md` editado
  por el usuario.
- **Workflows**: borrar `~/.ywai/workflows/*.json` y los agentes/comandos que
  esos JSON exportaron. ¿Incluyo `patrol.json` (¿es tuyo o de ywai?)?
- **Plugins**: sacar del `opencode.json`/`tui.json` las entradas `advisor`,
  `background-agents`, `background-agents-notify`, `jev-gate`, `jev-compaction`
  y `tui-logo`. ¿Saco también `trail-build`? (construye el grafo la primera vez;
  el MCP `trail` se queda igual).
- **`default_agent`**: borrar solo si vale uno de los valores que ywai manejaba
  (`build`, `plan`, `orchestrator`, `gentle-orchestrator`, `qa`,
  `qa-orchestrator`). Si el usuario eligió otro, se respeta.
- **AGENTS.md global**: `WriteAgentsMd` hoy **sobrescribe** el archivo entero
  (internal/agents/agents_md.go:24). Propuesta: no borrar el archivo; borrar
  solo si su contenido es exactamente el template de ywai. Si tiene markers
  (`<!-- ywai:... -->`), borrar solo el bloque. En esta máquina el archivo lo
  administra gentle-ai, así que no se toca.
- **Config**: migrar `~/.ywai/config.json` (legacy, 28 bytes) a
  `config.yaml` y borrar el JSON.

¿Aprobás este criterio? ¿Hay archivos que quieras conservar sí o sí?

---

### Q8. Compatibilidad de comandos

- `install` → `setup`: ¿dejo `install` como alias oculto por un release?
  Recomendación: sí.
- `tokenbank setup|configure`: ¿los dejo ocultos por un release?
  Recomendación: sí.
- `config get|set|list|reset`: ¿los elimino? No están en el target.
  Recomendación: eliminar; `config.yaml` se edita a mano o desde `ui`.
- `serve`/`stop`/autostart: ¿los elimino? `ui` puede levantar el servidor en
  foreground. Recomendación: eliminar autostart y `stop`; `serve` oculto por un
  release.

---

### Q9. `doctor` y `prompt-audit`

El brief dice "no editar skills más allá de remover boosters/fixed steps
flagged by `/doctor prompt-audit`". Ese comando **no existe** hoy (0 matches en
el repo).

- **A. Recomendada**: `doctor` = diagnóstico read-only; `doctor --fix` corre
  cleanup + re-apply; `doctor prompt-audit` escanea skills y reporta
  `MUST`/`IMPORTANT`/pasos fijos, con `--fix` para remover solo los patrones
  aprobados.
- **B. Solo pasada manual** ahora, sin comando. Reporto hallazgos y los
  editamos a mano.
- **C. No tocar skills** en este refactor.

Recomendación: **A** (el audit es chico y testeable), con la lista de patrones
aprobada por vos antes de aplicar.

---

### Q10. Un solo config file

Hoy: `~/.ywai/config.yaml` (23 KB, con `role_defaults`,
`orchestrator_profiles`, `vision_model`, tokenbank) y `~/.ywai/config.json`
(legacy). `defaults.jsonc` tiene `preset`, `sdd_mode`, `persona`, `groups`, y
`default_mcp` está en `config.yaml`.

- ¿Confirmás que el único archivo es `~/.ywai/config.yaml` con solo:
  `tokenbank_url`, `tokenbank_api_key`, `agents` (detectados), `mcp` (opt-in),
  `vision_model`?
- `role_defaults`, `orchestrator_profiles`, `active_orchestrator_profile`,
  `advisor_*`, `eval_*`: se borran. ¿OK?
- `defaults.jsonc`: se elimina el archivo y el loader. ¿OK?

---

### Q11. pi y omp

- ¿Siguen soportados en `setup`? El brief dice que sí.
- El skills path de `pi` apunta a
  `~/.pi/agent/npm/node_modules/gentle-pi/skills` (internal/agent/agent.go:66).
  ¿Lo cambio a `~/.pi/agent/skills`? Necesito verificar qué lee pi realmente;
  si no estás seguro, lo dejo como está y lo anoto como deuda.

---

### Q12. `uninstall`

Hoy son 1.200 líneas con profiles/envs y manejo de session DBs. El brief saca
`session`, `env` y `profile`.

- **A. Recomendada**: `uninstall` simple (agentes, skills, plugins, MCPs,
  config) + `--purge` para `~/.ywai`. Sin profiles/envs.
- **B. Conservar** el manejo de session DBs (archivar/borrar) y el resto
  recortarlo.

Recomendación: **A**.

---

### Q13. Beta y PRs

- "Ship behind the beta channel first": ¿querés que yo corte el tag
  `vX.Y.Z-beta.N`, o que deje el branch listo y lo taggeás vos?
- El cambio es grande. Propongo PRs encadenados, en este orden:
  1. Fix Claude Code MCP en un solo archivo (Q6) + tests.
  2. Cleanup de transición (Q7) + tests.
  3. Superficie de comandos: `setup`, `update`, `mcp add|remove`, `doctor`,
     `uninstall`; remoción de comandos viejos (Q1/Q8/Q9/Q10).
  4. UI mínima + borrado de control/configapi/toolsapi/workflows/evals (Q2).
  5. Docs + README (Q14).
  ¿OK con esta secuencia, o preferís un solo PR?

---

### Q14. Docs

README describe `ywai init` (README.md:47), que no existe. El site tiene
páginas de `evals`, `environments`, `workflows`, `panel` que desaparecen.

- ¿Reescribo README + `getting-started`, `cli`, `mcp`, `configuration`, `skills`
  y borro `evals`, `environments`, `workflows`, `panel`?
- ¿Mantengo el site Astro o alcanza con README + docs en Markdown?

---

## 3. Lo que ya verifiqué del brief (refs)

- `applyManaged` en `cmd/ywai/apply.go:291`; `install` y `update` lo comparten.
- TokenBank se aplica dos veces en `update`: `apply.go:403` y
  `commands.go:576`.
- `default_agent=orchestrator`: `apply.go:486` llama a `setDefaultAgent`
  (`root.go:880`).
- Re-export de workflows: `apply.go:412`.
- Template global de AGENTS.md: `internal/agents/agents_md_template.md`,
  escrito por `WriteAgentsMd` (`agents_md.go:24`) en `apply.go:461`.
- Manifest de plugins: `internal/plugins/manifest.json`.
- Path de skills de pi: `internal/agent/agent.go:66`.
- Claude Code MCP split: `internal/mcp/agent_config.go:46` vs
  `internal/agent/agent.go:304` + `internal/plugins/mcp.go:72`.
- `ywai init` en README: `README.md:47`; no existe el comando.
- Config muerta: `defaults.jsonc:7,10,13`; `default_mcp` en
  `internal/config/userconfig.go:53`.
- Tamaño: 46.791 líneas Go no-test; `control`+`configapi`+`toolsapi` = 15.053.
- TokenBank no configura Claude Code: `internal/tokenbank/configure.go:530`.
- API de TokenBank: targets `opencode|pi|copilot` (repo TokenBank,
  `src/api/setup.ts:310`).
- Docs de Claude Code: MCPs user-scope en `~/.claude.json`; `settings.json` no
  tiene `mcpServers`
  (https://code.claude.com/docs/en/mcp y
  https://code.claude.com/docs/en/self-hosted-environments-configuration).

## 4. Fuera de alcance confirmado

- Servir skills desde TokenBank (catálogo HTTP). `setup` puede dejar preparada
  una URL de catálogo a futuro, sin endpoint.
- Editar contenido de skills más allá de los boosters que marque el audit.

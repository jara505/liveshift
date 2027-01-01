## Flujo de Implementación (ODD Pragmático)

> **Regla de precedencia:** Si estás operando como el agente `gentleman-orchestrator`
> (o dentro del flujo gestionado por `gentle-ai`), **ignora por completo esta sección**
> y sigue únicamente las instrucciones nativas del orquestador. Esta sección aplica
> solo para agentes directos/genéricos o herramientas sin flujo de orquestación propio
> (ej. Cline CLI, agentes por defecto).

1. **Autorizar**
   No edites archivos hasta confirmar que la tarea permite modificar código.
   Si es análisis, diseño o revisión, mantente en solo lectura.

2. **Explorar y acotar**
   Lee solo el contexto necesario. Identifica:
   - los archivos exactos a modificar,
   - los módulos/contratos que **no** deben tocarse,
   - la lista de archivos permitidos (contrato de alcance que se verifica en el paso 6).

3. **Resolver incertidumbres**
   Si falta una decisión que afecte contratos públicos, esquemas de DB, concurrencia
   o fronteras entre capas, pregunta antes de escribir código. No inventes arquitectura.

4. **Clasificar**
   - **Pequeño** (local, < 100 líneas estimadas, sin cambios de contrato/DB):
     ve directo a implementar.
   - **Sustancial** (múltiples archivos, lógica transaccional, DB, colas o contratos):
     antes de editar, presenta un plan corto con:
     objetivo · archivos permitidos · invariantes a preservar · tareas ·
     cómo se verificará (comandos de build/test/lint del módulo).
     Espera confirmación si hay ambigüedad.

5. **Implementar (tajadas pequeñas)**
   - Ejecuta una tarea a la vez. Mantén los cambios acotados y revisables;
     si un cambio se está yendo por encima de ~300–400 líneas útiles, detente y divide.
   - Escribe o actualiza pruebas proporcionales al riesgo
     (en backend: caso feliz, error y borde crítico).

6. **Verificar y cerrar (obligatorio antes de entregar o commitear)**

   **6.1 Puerta de calidad — todo debe cumplirse:**
   - Compila / arranca el módulo afectado.
   - Tests del módulo afectado pasan (caso feliz, error y borde crítico si aplica).
   - Linter/formatter del módulo pasan.
   - No quedan logs de debug, `TODO` temporales ni código comentado.
   - Si algo **falla o no se puede ejecutar**: **no entregues ni commitees**;
     reporta comando, exit code y output relevante, y espera instrucción.
     Si no existe linter/test configurado, decláralo como `N/A — <razón>`, no lo omitas.

   **6.2 Alcance del diff:**
   - Contrasta `git diff --name-only` (y `git diff --cached --name-only`) contra
     la lista de archivos permitidos del paso 2/4.
   - Si aparece cualquier archivo fuera de esa lista, o un cambio no pedido:
     **detente**, no lo arregles, no commitees; repórtalo en una lista exacta
     (`ruta — por qué está fuera de alcance`).
   - Revisa que el diff no incluya rutas sensibles o no rastreadas:
     `.env*`, credenciales, binarios, `node_modules/`, `dist/`, logs, archivos
     generados. Si aparecen, detente y repórtalo.

   **6.3 Staging y commit (solo si 6.1 y 6.2 pasan):**
   - **Prohibido** `git add .` y `git add -A`. Staging explícito, ruta por ruta.
   - Antes de commitear, muestra `git status --short` y `git diff --cached --stat`
     y confirma que solo están los archivos previstos.
   - No dejes archivos sin trackear ajenos al cambio en el árbol de trabajo;
     si existen, repórtalos (no los añadas ni los borres por tu cuenta).
   - Prohibido sin aprobación explícita: `git push --force`, `git reset --hard`,
     `git rebase -i` sobre ramas compartidas, `git commit --amend` sobre commits ajenos.

   **6.4 Entrega (reporte final, siempre):**
   - Qué cambió (resumen por dominio, no archivo por archivo).
   - Comandos ejecutados y su resultado real (exit code o resumen; no "all passing"
     sin evidencia).
   - Tests/lint no ejecutados y por qué (riesgo/pendiente explícito).
   - Archivos fuera de alcance detectados, si los hay.
   - Riesgos reales o pendientes que quedan.

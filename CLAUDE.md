# Konto — Reglas para Claude Code

Konto es una aplicación web para controlar gastos e ingresos y detectar fugas de dinero.
Backend en Go, frontend en React, base de datos PostgreSQL. La especificación completa está en
`docs/ESPECIFICACION.md` y el trabajo se hace por etapas con los prompts de `docs/etapas/`.

## Reglas generales

- Responder y documentar en español de México.
- Identificadores del código y de la base de datos en inglés; comentarios, mensajes al usuario y documentación en español.
- Código legible, nunca ofuscado ni minimizado:
  - Saltos de línea, tabuladores e indentación normales (`gofmt` en Go; Prettier con 2 espacios en el frontend).
  - Cada función, tipo y componente lleva un comentario en español que explica qué hace y por qué.
  - En React, cada componente en su propio archivo cuando pase de unas 30 líneas. Nunca escribir una sección
    completa de JSX en una sola línea: un elemento por línea y los atributos largos en líneas separadas.
  - Las consultas SQL se escriben en varias líneas, con las columnas listadas.
- No hacer commits, etiquetas ni envíos al repositorio. Lo hace el propietario. Al terminar una etapa, dejar en
  el reporte los comandos para revisar los cambios, el mensaje de commit sugerido y la versión sugerida.
- No incluir secretos en el repositorio: solo archivos de ejemplo (`*.example`). Contraseñas y llaves locales
  van en `.local/`, que no se sube.
- Nunca subir al repositorio estados de cuenta, CFDI ni datos financieros reales. Las pruebas usan datos
  sintéticos generados por el propio proyecto (`testdata/`).
- No tocar otras bases de datos ni otros proyectos del equipo o del VPS (AIDEX, ADEL POS, ADEL POS Cloud).
- Las desviaciones del plan se registran en `docs/DECISIONS.md` (D-001 en adelante) con su motivo.

## Flujo de trabajo por sesión

1. Leer `docs/REANUDAR.md`. Si no existe, es la primera sesión de la etapa: leer completo el prompt de la
   etapa vigente y crear `docs/REANUDAR.md`.
2. Leer solo lo que `REANUDAR.md` indique para el siguiente paso: secciones concretas de
   `docs/ESPECIFICACION.md` (buscar el encabezado con `grep -n` y leer solo ese rango) y archivos concretos del código.
   No leer completa la especificación.
3. Antes de avanzar, comprobar que el proyecto compila y que las pruebas pasan. El comando está en `REANUDAR.md`.
4. Al cerrar cada paso, actualizar `REANUDAR.md` antes de seguir, porque la sesión puede cortarse por límite de uso.

## Uso de subagentes

- Por omisión, trabajar solo y paso a paso.
- Usar un agente solo cuando ahorre trabajo real: una búsqueda amplia que devuelva una respuesta corta, o una
  revisión independiente al final de la etapa.
- Máximo dos agentes a la vez. Darles solo el objetivo, los archivos concretos y lo que deben devolver.
- Ningún agente debe quedar abierto al cerrar un paso. Su resultado se incorpora al código o a `REANUDAR.md`.

## `docs/REANUDAR.md`

Es el único documento que la siguiente sesión necesita para continuar. Máximo unas 150 líneas y sin repetir
contenido de otros documentos. Contenido, en orden:

1. Etapa y prompt vigente (nombre y ruta).
2. Plan con los pasos numerados, marcados `[x]` hecho, `[~]` en curso o `[ ]` pendiente.
3. En curso: paso, archivos tocados y lo que falta para terminarlo.
4. Siguiente paso, con las secciones de la especificación y los archivos a leer.
5. Comandos para arrancar la base local, compilar y probar.
6. Decisiones, solo por número (D-001 en adelante). El detalle está en `docs/DECISIONS.md`.
7. Problemas abiertos: pruebas fallidas, dudas para el propietario y trabajo a medias.

Al cerrar cada paso el proyecto debe compilar y las pruebas deben pasar; si algo quedó roto, indicarlo en
"En curso". Al terminar la etapa, `REANUDAR.md` debe decir "Etapa terminada" y cuál es la siguiente.

## `AVANCE.md`

Registro largo para el propietario: qué se hizo en cada etapa, fecha, versión y notas relevantes.
`REANUDAR.md` es el registro corto para la siguiente sesión. No se mezclan.

## Comprobaciones antes de dar por terminado un paso

```
gofmt -l . && go build ./... && go vet ./... && go test ./...
cd web && npm run lint && npm run typecheck && npm test && npm run build
```

`KONTO_REQUIRE_DB=1 go test ./...` corre además las pruebas de integración contra la base local.
Sin esa variable, se omiten si la base no está disponible.

## Condiciones de detención

Detenerse y preguntar solo ante:
- `sudo` o instalación de software en el sistema.
- Servicios externos (correo real, cuentas en terceros).
- Riesgos irreversibles (borrar datos, reescribir migraciones ya aplicadas en el VPS).
- Cambios en el VPS: Claude Code escribe las guías y los archivos de `deploy/`; el propietario los aplica.

## Reporte al terminar cada etapa

Al final de la etapa, escribir en la conversación y en `AVANCE.md`:
1. Resumen de lo construido y lo que quedó fuera, con motivo.
2. Cómo probarlo a mano (pasos concretos).
3. Resultado de las comprobaciones.
4. Pasos para el propietario: `git status`, archivos a revisar, `git add`, el mensaje de commit sugerido
   (en español, primera línea de máximo 72 caracteres y cuerpo con viñetas) y la etiqueta de versión sugerida.
5. Pendientes y dudas para el propietario.

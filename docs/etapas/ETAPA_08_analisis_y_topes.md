# Etapa 8 — Recurrentes, gasto hormiga, fugas, tablero completo, topes y avisos

Versión al terminar: 0.8.0

## Objetivo

Responder las preguntas para las que existe Konto: en qué se va el dinero, qué gastos fijos hay y dónde están las
fugas; con topes mensuales por categoría y los avisos por correo que faltan.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 7.9, 12 (completa), 13 (completa), 15.3 (tablero, fugas, gastos fijos, topes).

## Pasos

1. Migraciones: `recurring_series`, `budgets`, `budget_alerts_sent`.
2. Detección de recurrentes (sección 12.2) en el worker, diaria por espacio, con pruebas para cada frecuencia,
   variación de importe y casos que no deben detectarse. Confirmar, ignorar, terminar y alta manual.
3. Vista "Gastos fijos": series confirmadas y MSI, total mensual comprometido y peso frente al ingreso esperado.
4. Gasto hormiga (sección 12.3) con umbral configurable por espacio.
5. Tablero "Fugas del mes" (sección 12.4).
6. Tablero principal completo (sección 12.5) con filtros globales y gráficas (Recharts, colores de la marca,
   legibles en modo claro y oscuro). Reemplaza el provisional de la etapa 3.
7. Topes (sección 13.1) con su vista de avance y avisos al 80 % y 100 %, una vez por mes y umbral.
8. Avisos restantes (sección 13.2): recurrente nuevo, subió de precio o no llegó; resumen semanal.
9. Revisión de rendimiento: las consultas del tablero con un espacio de prueba de 3 años de movimientos sintéticos
   (unos 15,000) deben responder en menos de 500 ms en la Mac; agregar índices o vistas materializadas si hace falta
   y registrarlo en `DECISIONS.md`.
10. Pruebas y comprobaciones. Revisión final con un agente independiente sobre permisos y RLS de todas las rutas
    (opcional, si ahorra trabajo).

## Criterios de aceptación

- Con datos sintéticos de un año, se detectan las suscripciones mensuales y la anual, y no se marca como recurrente
  un comercio con compras irregulares.
- El tablero de fugas muestra sin registrar, intereses y comisiones, hormiga, recurrentes nuevos y categorías arriba
  de su promedio.
- Un tope al 80 % envía un solo aviso en el mes.
- El resumen semanal llega el lunes en la zona horaria del espacio.

## Fuera de esta etapa

Producción en `konto.sicrat.com` y versión 1.0.0: el propietario decide cuándo, después de usar el entorno de pruebas.

## Reporte

Según `CLAUDE.md`. Commit sugerido: `Etapa 8: recurrentes, fugas, tablero y topes`; etiqueta `v0.8.0`.

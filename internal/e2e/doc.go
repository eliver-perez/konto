// Package e2e tiene las pruebas de punta a punta de Konto.
//
// A diferencia de las demás pruebas, estas no llaman al código de Go directamente: corren el
// binario ya compilado (el mismo archivo que se instalaría, con el frontend incrustado)
// contra una base temporal vacía y recorren por HTTP los criterios de aceptación de cada
// etapa:
//
//   - TestAcceptance (etapa 1): migrar, dar de alta al superadministrador, activar la
//     verificación en dos pasos, dar de alta un cliente, aceptar la invitación que llega por
//     correo, recordar el dispositivo, bloquear una cuenta por intentos fallidos y recuperar
//     una contraseña.
//   - TestSpacesAcceptance (etapa 2): el titular crea espacios, invita a sus usuarios hasta el
//     límite y les da un rol por espacio; cada quien ve solo sus espacios; revocar a un
//     usuario cierra sus sesiones; exigir la verificación en dos pasos obliga a activarla; se
//     cambia de app autenticadora sin perder el acceso; el correo en cola no se puede leer en
//     la base, y la bitácora del espacio dice quién cambió qué.
//   - TestLedgerAcceptance (etapa 3): cuentas, tarjetas, movimientos, transferencias, saldos,
//     verificación de saldo y tablero.
//   - TestMailWithoutServerAcceptance y TestBackupAndRestore (etapa 4): correos en cola sin
//     servidor de correo y respaldo con su prueba de restauración.
//   - TestCardsAcceptance (etapa 5): periodos de tarjeta, compra a 12 MSI, pago en dos partes y
//     el aviso de pago, que sale una sola vez por umbral y respeta «Mis avisos».
//
// Cada prueba levanta su propia instalación (deployment_test.go), así que se pueden correr
// por separado. Solo consultan la base directamente para revisar lo que la API no enseña:
// cómo quedó guardada la cola de correo y qué alcanza el rol de la aplicación con el alcance
// de un usuario.
//
// Las pruebas se omiten si no está definida la variable KONTO_E2E_BIN con la ruta del
// binario. La forma normal de correrlas es scripts/e2e.sh, que antes compila el binario.
package e2e

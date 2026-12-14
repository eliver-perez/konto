// Package e2e tiene la prueba de punta a punta de Konto.
//
// A diferencia de las demás pruebas, esta no llama al código de Go directamente: corre el
// binario ya compilado (el mismo archivo que se instalaría, con el frontend incrustado)
// contra una base temporal vacía y recorre por HTTP los criterios de aceptación de la etapa:
// migrar, dar de alta al superadministrador, activar la verificación en dos pasos, dar de
// alta un cliente, aceptar la invitación que llega por correo, recordar el dispositivo,
// bloquear una cuenta por intentos fallidos y recuperar una contraseña.
//
// La prueba se omite si no está definida la variable KONTO_E2E_BIN con la ruta del binario.
// La forma normal de correrla es scripts/e2e.sh, que antes compila el binario.
package e2e

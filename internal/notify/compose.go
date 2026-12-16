package notify

import (
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // Zonas horarias dentro del binario: el servidor puede no tenerlas instaladas.
)

// defaultTimezone es la zona horaria con la que se escriben las fechas de un correo cuando
// el usuario no tiene cliente (un superadministrador) o la zona de su cliente no es válida.
const defaultTimezone = "America/Monterrey"

// monthNames son las abreviaturas de los meses en español de México («09 dic 2026»).
var monthNames = [...]string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}

// Recipient es el destinatario de un correo.
type Recipient struct {
	// Email y Name son el correo y el nombre del usuario.
	Email string
	Name  string
	// Timezone es la zona horaria de su cliente. Vacía usa la de omisión.
	Timezone string
}

// greeting arma el saludo del correo.
func (recipient Recipient) greeting() string {
	name := strings.TrimSpace(recipient.Name)
	if name == "" {
		return "Hola:"
	}
	return "Hola, " + name + ":"
}

// formatTime escribe una fecha con hora en la zona del destinatario: «14 dic 2026, 14:05
// (hora de America/Monterrey)».
func (recipient Recipient) formatTime(at time.Time) string {
	return FormatLocalTime(at, recipient.Timezone)
}

// FormatLocalTime escribe una fecha con hora en una zona horaria, igual que en los correos:
// «14 dic 2026, 14:05 (hora de America/Monterrey)». Una zona vacía o desconocida usa la de
// omisión. Lo usan también los mensajes de la aplicación que dicen una hora al usuario.
func FormatLocalTime(at time.Time, zone string) string {
	location, err := time.LoadLocation(zone)
	if err != nil || zone == "" {
		zone = defaultTimezone
		location, err = time.LoadLocation(zone)
		if err != nil {
			zone, location = "UTC", time.UTC
		}
	}
	local := at.In(location)
	return fmt.Sprintf("%02d %s %d, %02d:%02d (hora de %s)",
		local.Day(), monthNames[local.Month()-1], local.Year(), local.Hour(), local.Minute(), zone)
}

// securityAdvice es el párrafo final de los avisos de seguridad.
const securityAdvice = "Si no fuiste tú, cambia tu contraseña de inmediato y avisa al administrador de Konto."

// Invitation arma el correo de invitación: un enlace de un solo uso para definir la
// contraseña. validFor es el tiempo que dura el enlace.
func Invitation(recipient Recipient, link string, validFor time.Duration, clientName string) Message {
	first := "Te dieron acceso a Konto, la aplicación para llevar el control claro de tu dinero."
	if clientName != "" {
		first = fmt.Sprintf("Te dieron acceso a Konto como parte de «%s».", clientName)
	}
	return render(recipient.Email, KindInvitation, content{
		Subject:     "Tu invitación a Konto",
		Greeting:    recipient.greeting(),
		Paragraphs:  []string{first, "Para entrar por primera vez, define tu contraseña con este enlace:"},
		ActionLabel: "Definir mi contraseña",
		ActionURL:   link,
		Closing: []string{
			fmt.Sprintf("El enlace es de un solo uso y vence en %s.", formatDuration(validFor)),
			"Si no esperabas esta invitación, puedes ignorar este correo.",
		},
	})
}

// PasswordReset arma el correo para restablecer la contraseña.
func PasswordReset(recipient Recipient, link string, validFor time.Duration) Message {
	return render(recipient.Email, KindPasswordReset, content{
		Subject:     "Restablece tu contraseña de Konto",
		Greeting:    recipient.greeting(),
		Paragraphs:  []string{"Recibimos una solicitud para restablecer la contraseña de tu cuenta de Konto."},
		ActionLabel: "Restablecer mi contraseña",
		ActionURL:   link,
		Closing: []string{
			fmt.Sprintf("El enlace es de un solo uso y vence en %s.", formatDuration(validFor)),
			"Si no lo pediste tú, ignora este correo: tu contraseña no cambia.",
		},
	})
}

// AccountLocked arma el aviso de que la cuenta se bloqueó por intentos fallidos.
func AccountLocked(recipient Recipient, until time.Time, ip string) Message {
	return render(recipient.Email, KindAccountLocked, content{
		Subject:  "Tu cuenta de Konto se bloqueó temporalmente",
		Greeting: recipient.greeting(),
		Paragraphs: []string{
			"Hubo varios intentos fallidos de entrar a tu cuenta, así que la bloqueamos por unos minutos para protegerla.",
		},
		Details: []detail{
			{Label: "Bloqueada hasta", Value: recipient.formatTime(until)},
			{Label: "Dirección IP", Value: orUnknown(ip)},
		},
		Closing: []string{
			"Si fuiste tú, espera a que pase el bloqueo e inténtalo de nuevo. Si olvidaste tu contraseña, usa «¿Olvidaste tu contraseña?» en la pantalla de inicio de sesión.",
			"Si no fuiste tú, alguien está intentando entrar a tu cuenta: cambia tu contraseña cuando termine el bloqueo y avisa al administrador de Konto.",
		},
	})
}

// AccountUnlocked arma el aviso de que el administrador desbloqueó la cuenta.
func AccountUnlocked(recipient Recipient) Message {
	return render(recipient.Email, KindAccountUnlocked, content{
		Subject:  "Tu cuenta de Konto se desbloqueó",
		Greeting: recipient.greeting(),
		Paragraphs: []string{
			"El administrador de Konto desbloqueó tu cuenta. Ya puedes iniciar sesión de nuevo.",
		},
		Closing: []string{"Si no pediste el desbloqueo, avisa al administrador de Konto."},
	})
}

// NewDevice arma el aviso de un inicio de sesión desde un navegador que no se había usado.
func NewDevice(recipient Recipient, device string, ip string, at time.Time) Message {
	return render(recipient.Email, KindNewDevice, content{
		Subject:    "Nuevo inicio de sesión en tu cuenta de Konto",
		Greeting:   recipient.greeting(),
		Paragraphs: []string{"Se inició sesión en tu cuenta desde un dispositivo o navegador que no habías usado antes."},
		Details: []detail{
			{Label: "Dispositivo", Value: orUnknown(device)},
			{Label: "Dirección IP", Value: orUnknown(ip)},
			{Label: "Fecha", Value: recipient.formatTime(at)},
		},
		Closing: []string{
			"Si fuiste tú, no tienes que hacer nada.",
			securityAdvice + " En «Mi cuenta» puedes cerrar las sesiones abiertas.",
		},
	})
}

// PasswordChanged arma el aviso de que la contraseña cambió. byReset indica si fue con el
// enlace de restablecimiento.
func PasswordChanged(recipient Recipient, at time.Time, ip string, byReset bool) Message {
	how := "Se cambió la contraseña de tu cuenta de Konto."
	if byReset {
		how = "Se restableció la contraseña de tu cuenta de Konto con el enlace enviado a este correo."
	}
	return render(recipient.Email, KindPasswordChanged, content{
		Subject:  "Tu contraseña de Konto cambió",
		Greeting: recipient.greeting(),
		Paragraphs: []string{
			how,
			"Por seguridad se cerraron todas las sesiones abiertas y se olvidaron los dispositivos recordados.",
		},
		Details: []detail{
			{Label: "Fecha", Value: recipient.formatTime(at)},
			{Label: "Dirección IP", Value: orUnknown(ip)},
		},
		Closing: []string{"Si no fuiste tú, restablece tu contraseña de inmediato desde «¿Olvidaste tu contraseña?» y avisa al administrador de Konto."},
	})
}

// TwoFactorEnabled arma el aviso de que se activó (o se cambió de aplicación) la verificación
// en dos pasos.
func TwoFactorEnabled(recipient Recipient, at time.Time, replaced bool) Message {
	what := "Se activó la verificación en dos pasos en tu cuenta de Konto."
	if replaced {
		what = "Se cambió la aplicación de verificación en dos pasos de tu cuenta de Konto. Los códigos de recuperación anteriores ya no sirven."
	}
	return render(recipient.Email, KindTwoFactorEnabled, content{
		Subject:    "Verificación en dos pasos activada en Konto",
		Greeting:   recipient.greeting(),
		Paragraphs: []string{what, "A partir de ahora, al iniciar sesión se te pedirá un código de tu aplicación autenticadora."},
		Details:    []detail{{Label: "Fecha", Value: recipient.formatTime(at)}},
		Closing:    []string{"Guarda tus códigos de recuperación en un lugar seguro.", securityAdvice},
	})
}

// TwoFactorDisabled arma el aviso de que el propio usuario desactivó la verificación en dos pasos.
func TwoFactorDisabled(recipient Recipient, at time.Time) Message {
	return render(recipient.Email, KindTwoFactorDisabled, content{
		Subject:    "Verificación en dos pasos desactivada en Konto",
		Greeting:   recipient.greeting(),
		Paragraphs: []string{"Se desactivó la verificación en dos pasos en tu cuenta de Konto. Tu cuenta queda protegida solo por tu contraseña."},
		Details:    []detail{{Label: "Fecha", Value: recipient.formatTime(at)}},
		Closing:    []string{securityAdvice},
	})
}

// TwoFactorReset arma el aviso de que el administrador restableció la verificación en dos pasos.
func TwoFactorReset(recipient Recipient, at time.Time) Message {
	return render(recipient.Email, KindTwoFactorReset, content{
		Subject:  "Se restableció tu verificación en dos pasos de Konto",
		Greeting: recipient.greeting(),
		Paragraphs: []string{
			"El administrador de Konto restableció la verificación en dos pasos de tu cuenta: se quitó la aplicación autenticadora, se borraron tus códigos de recuperación, se cerraron tus sesiones y se olvidaron tus dispositivos recordados.",
			"La próxima vez que inicies sesión solo se te pedirá tu contraseña. Te recomendamos activar de nuevo la verificación en dos pasos desde «Mi cuenta».",
		},
		Details: []detail{{Label: "Fecha", Value: recipient.formatTime(at)}},
		Closing: []string{"Si no pediste este cambio, avisa al administrador de Konto y cambia tu contraseña."},
	})
}

// RecoveryCodesRegenerated arma el aviso de que se generaron códigos de recuperación nuevos.
func RecoveryCodesRegenerated(recipient Recipient, at time.Time) Message {
	return render(recipient.Email, KindRecoveryCodesRegenerated, content{
		Subject:    "Nuevos códigos de recuperación en Konto",
		Greeting:   recipient.greeting(),
		Paragraphs: []string{"Se generaron códigos de recuperación nuevos para tu cuenta de Konto. Los anteriores ya no sirven."},
		Details:    []detail{{Label: "Fecha", Value: recipient.formatTime(at)}},
		Closing:    []string{securityAdvice},
	})
}

// RecoveryCodeUsed arma el aviso de que se usó un código de recuperación para entrar.
// remaining es cuántos códigos quedan sin usar.
func RecoveryCodeUsed(recipient Recipient, at time.Time, ip string, remaining int) Message {
	left := fmt.Sprintf("Te quedan %d códigos de recuperación.", remaining)
	switch remaining {
	case 0:
		left = "Ya no te quedan códigos de recuperación: genera nuevos desde «Mi cuenta»."
	case 1:
		left = "Te queda 1 código de recuperación: te conviene generar nuevos desde «Mi cuenta»."
	}
	return render(recipient.Email, KindRecoveryCodeUsed, content{
		Subject:    "Se usó un código de recuperación en Konto",
		Greeting:   recipient.greeting(),
		Paragraphs: []string{"Se inició sesión en tu cuenta de Konto con un código de recuperación en lugar del código de tu aplicación autenticadora.", left},
		Details: []detail{
			{Label: "Fecha", Value: recipient.formatTime(at)},
			{Label: "Dirección IP", Value: orUnknown(ip)},
		},
		Closing: []string{securityAdvice},
	})
}

// formatDuration escribe una duración en palabras: «30 minutos», «48 horas».
func formatDuration(duration time.Duration) string {
	if duration >= time.Hour && duration%time.Hour == 0 {
		hours := int(duration / time.Hour)
		if hours == 1 {
			return "1 hora"
		}
		return fmt.Sprintf("%d horas", hours)
	}
	minutes := int(duration / time.Minute)
	if minutes == 1 {
		return "1 minuto"
	}
	return fmt.Sprintf("%d minutos", minutes)
}

// orUnknown devuelve el texto, o «desconocido» si está vacío.
func orUnknown(text string) string {
	if strings.TrimSpace(text) == "" {
		return "desconocido"
	}
	return text
}

// TestEmail arma el correo de prueba de «konto admin send-test-email» (paso 5 del prompt de la
// etapa 4): sirve para comprobar que el servidor de correo está bien configurado. Dice el
// entorno y la hora de envío, y enlaza a Konto. No pasa por la cola.
func TestEmail(to string, env string, publicURL string, at time.Time) Message {
	return render(to, KindTest, content{
		Subject:  "Correo de prueba de Konto (" + env + ")",
		Greeting: "Hola:",
		Paragraphs: []string{
			fmt.Sprintf("Este es un correo de prueba de Konto, entorno %s. Si lo recibiste, el servidor de correo está bien configurado.", env),
			"Se envió el " + FormatLocalTime(at, "") + ".",
		},
		ActionLabel: "Abrir Konto",
		ActionURL:   publicURL,
		Closing:     []string{"No hace falta hacer nada más."},
	})
}

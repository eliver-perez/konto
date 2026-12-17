package notify

import (
	"strings"
	"testing"
	"time"
)

// testRecipient es el destinatario sintético de las pruebas.
var testRecipient = Recipient{Email: "ana@example.test", Name: "Ana Pérez", Timezone: "America/Monterrey"}

// testMoment es el 14 de diciembre de 2026 a las 18:05 UTC (12:05 en Monterrey).
var testMoment = time.Date(2026, time.December, 14, 18, 5, 0, 0, time.UTC)

// TestEveryMessageHasBothBodies comprueba que todos los correos traen destinatario, asunto,
// tipo y las dos versiones del cuerpo con el saludo y el pie.
func TestEveryMessageHasBothBodies(t *testing.T) {
	messages := map[string]Message{
		KindInvitation:               Invitation(testRecipient, "https://konto.example.test/invitacion#token=abc", 48*time.Hour, "Familia Pérez"),
		KindPasswordReset:            PasswordReset(testRecipient, "https://konto.example.test/restablecer#token=abc", 30*time.Minute),
		KindAccountLocked:            AccountLocked(testRecipient, testMoment, "203.0.113.7"),
		KindAccountUnlocked:          AccountUnlocked(testRecipient),
		KindNewDevice:                NewDevice(testRecipient, "Safari en macOS", "203.0.113.7", testMoment),
		KindPasswordChanged:          PasswordChanged(testRecipient, testMoment, "203.0.113.7", false),
		KindTwoFactorEnabled:         TwoFactorEnabled(testRecipient, testMoment, false),
		KindTwoFactorDisabled:        TwoFactorDisabled(testRecipient, testMoment),
		KindTwoFactorReset:           TwoFactorReset(testRecipient, testMoment),
		KindRecoveryCodesRegenerated: RecoveryCodesRegenerated(testRecipient, testMoment),
		KindRecoveryCodeUsed:         RecoveryCodeUsed(testRecipient, testMoment, "203.0.113.7", 9),
		KindPaymentDue:               PaymentDue(testRecipient, testPaymentDue),
	}
	for kind, message := range messages {
		if message.Kind != kind {
			t.Errorf("%s: el tipo del mensaje es %q", kind, message.Kind)
		}
		if message.To != "ana@example.test" {
			t.Errorf("%s: destinatario %q", kind, message.To)
		}
		if strings.TrimSpace(message.Subject) == "" || strings.ContainsAny(message.Subject, "\r\n") {
			t.Errorf("%s: el asunto debe ser una línea con texto: %q", kind, message.Subject)
		}
		for version, body := range map[string]string{"texto": message.Text, "HTML": message.HTML} {
			if !strings.Contains(body, "Hola, Ana Pérez:") {
				t.Errorf("%s (%s): falta el saludo", kind, version)
			}
			if !strings.Contains(body, "Konto — Control claro de tu dinero.") {
				t.Errorf("%s (%s): falta el pie", kind, version)
			}
		}
		if !strings.HasPrefix(message.HTML, "<!DOCTYPE html>") {
			t.Errorf("%s: la versión HTML debe ser un documento completo", kind)
		}
		// Los correos no cargan nada de fuera: ni imágenes, ni hojas de estilo, ni scripts.
		for _, forbidden := range []string{"<img", "<script", "<link", "src="} {
			if strings.Contains(message.HTML, forbidden) {
				t.Errorf("%s: el HTML no debe traer %q", kind, forbidden)
			}
		}
	}
}

// TestLinksAndValidity comprueba que los correos con enlace lo traen en las dos versiones y
// dicen cuánto dura.
func TestLinksAndValidity(t *testing.T) {
	const link = "https://konto.example.test/invitacion#token=AbC_123-xyz"
	invitation := Invitation(testRecipient, link, 48*time.Hour, "Familia Pérez")
	if !strings.Contains(invitation.Text, link) || !strings.Contains(invitation.HTML, `href="`+link+`"`) {
		t.Error("la invitación debe traer el enlace en el texto y en el botón")
	}
	if !strings.Contains(invitation.Text, "48 horas") || !strings.Contains(invitation.Text, "«Familia Pérez»") {
		t.Errorf("la invitación debe decir la vigencia y el cliente:\n%s", invitation.Text)
	}
	withoutClient := Invitation(testRecipient, link, 48*time.Hour, "")
	if strings.Contains(withoutClient.Text, "«»") {
		t.Error("sin cliente no debe quedar un nombre vacío entre comillas")
	}

	reset := PasswordReset(testRecipient, "https://konto.example.test/restablecer#token=abc", 30*time.Minute)
	if !strings.Contains(reset.Text, "30 minutos") || !strings.Contains(reset.Text, "/restablecer#token=abc") {
		t.Errorf("el restablecimiento debe traer el enlace y la vigencia:\n%s", reset.Text)
	}
}

// TestDatesUseTheRecipientTimezone comprueba que las fechas salen en la zona horaria del
// cliente y en español, y que una zona desconocida usa la de omisión.
func TestDatesUseTheRecipientTimezone(t *testing.T) {
	locked := AccountLocked(testRecipient, testMoment, "203.0.113.7")
	if !strings.Contains(locked.Text, "14 dic 2026, 12:05 (hora de America/Monterrey)") {
		t.Errorf("la fecha debía salir en hora de Monterrey:\n%s", locked.Text)
	}
	if !strings.Contains(locked.Text, "Dirección IP: 203.0.113.7") {
		t.Errorf("el aviso debe decir desde qué dirección fue:\n%s", locked.Text)
	}

	tijuana := Recipient{Email: "ana@example.test", Name: "Ana", Timezone: "America/Tijuana"}
	if text := TwoFactorDisabled(tijuana, testMoment).Text; !strings.Contains(text, "14 dic 2026, 10:05 (hora de America/Tijuana)") {
		t.Errorf("la fecha debía salir en hora de Tijuana:\n%s", text)
	}

	for _, zone := range []string{"", "No/Existe"} {
		recipient := Recipient{Email: "ana@example.test", Name: "Ana", Timezone: zone}
		if text := TwoFactorDisabled(recipient, testMoment).Text; !strings.Contains(text, "12:05 (hora de America/Monterrey)") {
			t.Errorf("con la zona %q debía usarse la de omisión:\n%s", zone, text)
		}
	}

	unknown := NewDevice(testRecipient, "", "", testMoment)
	if strings.Count(unknown.Text, "desconocido") != 2 {
		t.Errorf("los datos que faltan se escriben como «desconocido»:\n%s", unknown.Text)
	}
}

// TestHTMLEscapesUserText comprueba que un nombre con HTML no se interpreta en el correo.
func TestHTMLEscapesUserText(t *testing.T) {
	hostile := Recipient{Email: "ana@example.test", Name: `<script>alert("x")</script>`}
	message := Invitation(hostile, "https://konto.example.test/invitacion#token=abc", time.Hour, `<b>Cliente</b>`)
	if strings.Contains(message.HTML, "<script>") || strings.Contains(message.HTML, "<b>Cliente</b>") {
		t.Errorf("el HTML del correo no escapó el texto del usuario:\n%s", message.HTML)
	}
	if !strings.Contains(message.HTML, "&lt;script&gt;") {
		t.Error("el nombre debía aparecer escapado")
	}

	blank := Recipient{Email: "ana@example.test", Name: "   "}
	if text := AccountUnlocked(blank).Text; !strings.HasPrefix(text, "Hola:\n") {
		t.Errorf("sin nombre el saludo es «Hola:»:\n%s", text)
	}
}

// TestRecoveryCodesLeftWording comprueba el texto según cuántos códigos quedan.
func TestRecoveryCodesLeftWording(t *testing.T) {
	cases := map[int]string{
		9: "Te quedan 9 códigos de recuperación.",
		1: "Te queda 1 código de recuperación",
		0: "Ya no te quedan códigos de recuperación",
	}
	for remaining, want := range cases {
		text := RecoveryCodeUsed(testRecipient, testMoment, "203.0.113.7", remaining).Text
		if !strings.Contains(text, want) {
			t.Errorf("con %d códigos debía decir %q:\n%s", remaining, want, text)
		}
	}
}

// TestFormatDuration comprueba cómo se escriben las vigencias.
func TestFormatDuration(t *testing.T) {
	cases := map[time.Duration]string{
		time.Minute:      "1 minuto",
		30 * time.Minute: "30 minutos",
		time.Hour:        "1 hora",
		48 * time.Hour:   "48 horas",
		90 * time.Minute: "90 minutos",
	}
	for duration, want := range cases {
		if got := formatDuration(duration); got != want {
			t.Errorf("formatDuration(%v) = %q, se esperaba %q", duration, got, want)
		}
	}
}

// TestCleanErrorText comprueba que el texto de un error de envío se puede guardar siempre:
// sin bytes nulos, en UTF-8 válido y recortado sin partir un carácter.
func TestCleanErrorText(t *testing.T) {
	if got := cleanErrorText("fall\x00o \xff aquí"); got != "fallo ? aquí" {
		t.Errorf("limpieza inesperada: %q", got)
	}
	long := strings.Repeat("ñ", maxErrorLength)
	cut := cleanErrorText(long)
	if len(cut) > maxErrorLength || !strings.HasPrefix(long, cut) || strings.ToValidUTF8(cut, "?") != cut {
		t.Errorf("el recorte dejó %d bytes o partió un carácter", len(cut))
	}
	if cleanErrorText("corto") != "corto" {
		t.Error("un texto corto no debe cambiar")
	}
}

// testPaymentDue es un aviso de límite de pago sintético.
var testPaymentDue = PaymentDueNotice{
	SpaceName:      "Casa",
	CardName:       "Oro",
	Last4:          "4321",
	Currency:       "MXN",
	DueDate:        "2026-12-25",
	DaysLeft:       5,
	TargetCents:    1234567,
	PaidCents:      100000,
	RemainingCents: 1134567,
	MinimumCents:   45600,
	Link:           "https://konto.example.test/tarjetas/abc?espacio=def",
}

// TestPaymentDue comprueba el aviso de límite de pago: la tarjeta con sus últimos cuatro
// dígitos, la fecha, los montos, el enlace y el texto según los días que faltan o si la meta o
// el mínimo son estimados (D-062).
func TestPaymentDue(t *testing.T) {
	message := PaymentDue(testRecipient, testPaymentDue)
	if message.Subject != "Pago de tu tarjeta Oro: vence el 25 dic 2026" {
		t.Errorf("asunto inesperado: %q", message.Subject)
	}
	for _, want := range []string{
		"«Oro» (terminación 4321) del espacio «Casa» faltan 5 días, el 25 dic 2026.",
		"$12,345.67 MXN",
		"$1,000.00 MXN",
		"$11,345.67 MXN",
		"$456.00 MXN",
		"https://konto.example.test/tarjetas/abc?espacio=def",
		"Mis avisos",
	} {
		if !strings.Contains(message.Text, want) {
			t.Errorf("el texto debía decir %q:\n%s", want, message.Text)
		}
	}
	if strings.Contains(message.Text, "estimado") {
		t.Errorf("con montos confirmados el aviso no debe hablar de estimados:\n%s", message.Text)
	}
	notice := testPaymentDue
	notice.DaysLeft = 0
	notice.Estimated = true
	notice.Last4 = ""
	message = PaymentDue(testRecipient, notice)
	for _, want := range []string{
		"tarjeta «Oro» del espacio «Casa» es hoy",
		"Pago para no generar intereses (estimado)",
		"Confírmalo con tu estado de cuenta",
	} {
		if !strings.Contains(message.Text, want) {
			t.Errorf("el aviso del día límite con meta estimada debía decir %q:\n%s", want, message.Text)
		}
	}
	if strings.Contains(message.Text, "Pago mínimo (estimado)") {
		t.Errorf("el mínimo confirmado no debe decir estimado:\n%s", message.Text)
	}
	notice.MinimumEstimated = true
	message = PaymentDue(testRecipient, notice)
	for _, want := range []string{"Pago mínimo (estimado)", "Confírmalos con tu estado de cuenta"} {
		if !strings.Contains(message.Text, want) {
			t.Errorf("el aviso con los dos montos estimados debía decir %q:\n%s", want, message.Text)
		}
	}
	notice.Estimated = false
	message = PaymentDue(testRecipient, notice)
	if !strings.Contains(message.Text, "El pago mínimo es estimado") || !strings.Contains(message.HTML, "Pago mínimo (estimado)") {
		t.Errorf("el aviso con solo el mínimo estimado debía decirlo:\n%s", message.Text)
	}
}

// TestFormatMoney comprueba el formato de los importes de los correos.
func TestFormatMoney(t *testing.T) {
	cases := map[int64]string{
		0:         "$0.00 MXN",
		5:         "$0.05 MXN",
		99999:     "$999.99 MXN",
		100000:    "$1,000.00 MXN",
		123456789: "$1,234,567.89 MXN",
		-5000:     "-$50.00 MXN",
	}
	for cents, want := range cases {
		if got := FormatMoney(cents, "MXN"); got != want {
			t.Errorf("%d: se esperaba %q y salió %q", cents, want, got)
		}
	}
	if got := FormatDate("2027-02-05"); got != "05 feb 2027" {
		t.Errorf("fecha inesperada: %q", got)
	}
}

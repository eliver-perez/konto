package auth

import (
	"bytes"
	"encoding/base32"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestTwoFactorSetupAndLogin recorre la activación de la verificación en dos pasos y el
// inicio de sesión en dos tiempos: contraseña, sesión intermedia y código.
func TestTwoFactorSetupAndLogin(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	identity := f.login("ana@example.test", testPassword, request).Session.Identity

	setup, err := f.service.BeginTwoFactorSetup(f.ctx, identity, testPassword, "", request)
	if err != nil {
		t.Fatalf("no se pudo iniciar la activación: %v", err)
	}
	if len(setup.Secret) != 32 {
		t.Errorf("el secreto debía tener 32 caracteres en base32 y tiene %d", len(setup.Secret))
	}
	if !strings.HasPrefix(setup.URI, "otpauth://totp/") || !strings.Contains(setup.URI, "secret="+setup.Secret) {
		t.Errorf("la dirección otpauth no trae el secreto: %s", setup.URI)
	}
	if !bytes.HasPrefix(setup.QRPNG, []byte("\x89PNG\r\n\x1a\n")) {
		t.Error("el código QR debía ser una imagen PNG")
	}
	summary, err := f.service.Summary(f.ctx, identity)
	if err != nil || summary.TwoFactorEnabled {
		t.Fatalf("antes de confirmar el código no debía quedar activa (error: %v)", err)
	}

	if _, err := f.service.ConfirmTwoFactorSetup(f.ctx, identity, f.wrongCode(setup.Secret), request); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("un código incorrecto no debía activar nada: %v", err)
	}
	codes, err := f.service.ConfirmTwoFactorSetup(f.ctx, identity, f.codeNow(setup.Secret), request)
	if err != nil {
		t.Fatalf("el código correcto debía activar la verificación: %v", err)
	}
	if len(codes) != RecoveryCodeCount {
		t.Errorf("se esperaban %d códigos de recuperación y llegaron %d", RecoveryCodeCount, len(codes))
	}
	summary, err = f.service.Summary(f.ctx, identity)
	if err != nil || !summary.TwoFactorEnabled || summary.RecoveryCodesRemaining != RecoveryCodeCount {
		t.Errorf("el resumen de la cuenta no refleja la activación: %+v (error: %v)", summary, err)
	}
	if f.mailCount("two_factor_enabled", "ana@example.test") != 1 || f.auditCount("auth.2fa_enabled", userID) != 1 {
		t.Error("la activación debía avisarse por correo y quedar en la bitácora")
	}

	// El secreto se guarda cifrado: en la base no aparecen sus bytes.
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(setup.Secret)
	if err != nil {
		t.Fatal(err)
	}
	const readSecret = `
		SELECT
			totp_secret_enc,
			totp_pending_enc
		FROM users
		WHERE id = $1`
	var stored, pendingSecret []byte
	if err := f.database.Owner.Pool().QueryRow(f.ctx, readSecret, userID).Scan(&stored, &pendingSecret); err != nil {
		t.Fatal(err)
	}
	if len(stored) == 0 || bytes.Contains(stored, raw) {
		t.Error("el secreto TOTP debía guardarse cifrado")
	}
	if pendingSecret != nil {
		t.Error("al confirmar, el secreto pendiente debía borrarse")
	}

	// Desde ahora la contraseña sola no alcanza: da una sesión intermedia de 10 minutos.
	first := f.login("ana@example.test", testPassword, request)
	if !first.TwoFactorRequired {
		t.Fatal("con dos pasos activos debía pedirse el código")
	}
	if first.DeviceToken != "" || first.Trusted != nil {
		t.Error("la sesión intermedia no entrega cookies de dispositivo")
	}
	if want := f.clock.Now().Add(PendingSessionLifetime); !first.Session.Expires.Equal(want) {
		t.Errorf("la sesión intermedia vence en %v y debía vencer en %v", first.Session.Expires, want)
	}
	if pending := f.resolve(first.Session.Token); !pending.PendingTwoFactor {
		t.Error("la sesión intermedia debía marcarse como pendiente del código")
	}

	if _, err := f.service.VerifyTwoFactor(f.ctx, first.Session.Token, f.wrongCode(setup.Secret), false, request); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("un código incorrecto no debía dar acceso: %v", err)
	}
	// El código con el que se confirmó la activación ya se usó: no vale otra vez.
	if _, err := f.service.VerifyTwoFactor(f.ctx, first.Session.Token, f.codeNow(setup.Secret), false, request); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("un código ya usado no debía aceptarse: %v", err)
	}

	accepted := f.nextCode(setup.Secret)
	verified, err := f.service.VerifyTwoFactor(f.ctx, first.Session.Token, accepted, false, request)
	if err != nil {
		t.Fatalf("el código correcto debía dar acceso: %v", err)
	}
	if verified.TwoFactorRequired || verified.Session.Token == first.Session.Token {
		t.Error("al aceptar el código debía crearse una sesión nueva, con otro token")
	}
	f.expectNoSession(first.Session.Token, "la sesión intermedia después del código")
	if full := f.resolve(verified.Session.Token); full.PendingTwoFactor || !full.TwoFactorEnabled {
		t.Errorf("la sesión completa no tiene el estado esperado: %+v", full)
	}

	// Repetir el mismo código en otro inicio de sesión no funciona.
	second := f.login("ana@example.test", testPassword, request)
	if _, err := f.service.VerifyTwoFactor(f.ctx, second.Session.Token, accepted, false, request); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("el mismo código no debía aceptarse dos veces: %v", err)
	}

	// La sesión intermedia vence a los 10 minutos.
	third := f.login("ana@example.test", testPassword, request)
	f.clock.Advance(PendingSessionLifetime)
	if _, err := f.service.VerifyTwoFactor(f.ctx, third.Session.Token, f.codeNow(setup.Secret), false, request); !errors.Is(err, ErrNotAuthenticated) {
		t.Errorf("pasados 10 minutos hay que empezar de nuevo: %v", err)
	}
	if _, err := f.service.VerifyTwoFactor(f.ctx, "no-es-un-token", f.codeNow(setup.Secret), false, request); !errors.Is(err, ErrNotAuthenticated) {
		t.Errorf("sin sesión intermedia no hay nada que verificar: %v", err)
	}
	// Una sesión completa no sirve como sesión intermedia.
	if _, err := f.service.VerifyTwoFactor(f.ctx, verified.Session.Token, f.nextCode(setup.Secret), false, request); !errors.Is(err, ErrNotAuthenticated) {
		t.Errorf("una sesión completa no es una sesión intermedia: %v", err)
	}
}

// TestRememberedDevice comprueba el criterio de aceptación: con «recordar este dispositivo»
// no se pide el código durante 90 días, y al cambiar la contraseña se vuelve a pedir.
func TestRememberedDevice(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	secret, _ := f.enableTwoFactor(f.login("ana@example.test", testPassword, request).Session.Identity, testPassword)

	remembered := f.loginWithCode("ana@example.test", testPassword, secret, true, request)
	if remembered.Trusted == nil {
		t.Fatal("al pedir recordar el dispositivo debía entregarse su cookie")
	}
	if want := f.clock.Now().Add(TrustedDeviceLifetime); !remembered.Trusted.Expires.Equal(want) {
		t.Errorf("el dispositivo se recuerda hasta %v y debía ser hasta %v", remembered.Trusted.Expires, want)
	}
	browser := request
	browser.TrustedToken = remembered.Trusted.Token

	devices, err := f.service.ListTrustedDevices(f.ctx, f.resolve(remembered.Session.Token), browser.TrustedToken)
	if err != nil || len(devices) != 1 || !devices[0].Current || devices[0].Label == "" {
		t.Errorf("la lista de dispositivos recordados no es la esperada: %+v (error: %v)", devices, err)
	}

	// Casi 90 días después, ese navegador sigue entrando sin código.
	f.clock.Advance(TrustedDeviceLifetime - time.Hour)
	if f.login("ana@example.test", testPassword, browser).TwoFactorRequired {
		t.Fatal("el dispositivo recordado no debía pedir el código dentro de los 90 días")
	}
	// Otro navegador sí lo pide.
	if !f.login("ana@example.test", testPassword, request).TwoFactorRequired {
		t.Error("un navegador sin la cookie debía pedir el código")
	}
	if got := f.auditCount("auth.login", userID); got != 3 {
		t.Errorf("bitácora: %d inicios de sesión completos y debían ser 3", got)
	}

	// La cookie de un usuario no le sirve a otro.
	_, _ = f.activeUser("beto@example.test")
	otherSecret, _ := f.enableTwoFactor(f.login("beto@example.test", testPassword, request).Session.Identity, testPassword)
	if !f.login("beto@example.test", testPassword, browser).TwoFactorRequired {
		t.Error("el dispositivo recordado de Ana no debía valer para Beto")
	}
	_ = otherSecret

	// Cumplidos los 90 días se vuelve a pedir el código.
	f.clock.Advance(time.Hour)
	if !f.login("ana@example.test", testPassword, browser).TwoFactorRequired {
		t.Fatal("a los 90 días el dispositivo deja de estar recordado")
	}

	// Al cambiar la contraseña se olvidan los dispositivos recordados.
	again := f.loginWithCode("ana@example.test", testPassword, secret, true, request)
	browser.TrustedToken = again.Trusted.Token
	if f.login("ana@example.test", testPassword, browser).TwoFactorRequired {
		t.Fatal("el dispositivo recién recordado no debía pedir el código")
	}
	if err := f.service.ChangePassword(f.ctx, f.resolve(again.Session.Token), testPassword, testOtherPassword, request); err != nil {
		t.Fatalf("no se pudo cambiar la contraseña: %v", err)
	}
	if !f.login("ana@example.test", testOtherPassword, browser).TwoFactorRequired {
		t.Fatal("después de cambiar la contraseña debía pedirse el código otra vez")
	}
	const remaining = `
		SELECT count(*)
		FROM trusted_devices
		WHERE user_id = $1`
	if f.count(remaining, userID) != 0 {
		t.Error("al cambiar la contraseña debían borrarse los dispositivos recordados")
	}
}

// TestForgetTrustedDevice comprueba que el usuario puede olvidar un dispositivo recordado
// desde Mi cuenta y que no puede tocar los de otra persona.
func TestForgetTrustedDevice(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")
	f.activeUser("beto@example.test")
	request := info("203.0.113.10")
	secret, _ := f.enableTwoFactor(f.login("ana@example.test", testPassword, request).Session.Identity, testPassword)

	remembered := f.loginWithCode("ana@example.test", testPassword, secret, true, request)
	identity := f.resolve(remembered.Session.Token)
	browser := request
	browser.TrustedToken = remembered.Trusted.Token

	devices, err := f.service.ListTrustedDevices(f.ctx, identity, "")
	if err != nil || len(devices) != 1 || devices[0].Current {
		t.Fatalf("lista de dispositivos inesperada: %+v (error: %v)", devices, err)
	}

	stranger := f.login("beto@example.test", testPassword, request).Session.Identity
	if err := f.service.DeleteTrustedDevice(f.ctx, stranger, devices[0].ID, request); !errors.Is(err, ErrNotFound) {
		t.Errorf("nadie puede olvidar un dispositivo ajeno: %v", err)
	}
	if err := f.service.DeleteTrustedDevice(f.ctx, identity, "no-es-un-identificador", request); !errors.Is(err, ErrNotFound) {
		t.Errorf("un identificador inválido debía responder «no encontrado»: %v", err)
	}

	if err := f.service.DeleteTrustedDevice(f.ctx, identity, devices[0].ID, request); err != nil {
		t.Fatalf("no se pudo olvidar el dispositivo: %v", err)
	}
	if !f.login("ana@example.test", testPassword, browser).TwoFactorRequired {
		t.Error("el dispositivo olvidado debía volver a pedir el código")
	}
	if f.auditCount("auth.trusted_device_removed", userID) != 1 {
		t.Error("olvidar un dispositivo debía quedar en la bitácora")
	}
}

// TestRecoveryCodesAreSingleUse comprueba el acceso con un código de recuperación, que cada
// código sirve una sola vez y que al regenerarlos los anteriores dejan de valer.
func TestRecoveryCodesAreSingleUse(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	secret, codes := f.enableTwoFactor(f.login("ana@example.test", testPassword, request).Session.Identity, testPassword)

	// Se acepta escrito con mayúsculas y con espacios en lugar de guiones.
	typed := strings.ToUpper(strings.ReplaceAll(codes[0], "-", " "))
	first := f.login("ana@example.test", testPassword, request)
	entered, err := f.service.VerifyTwoFactor(f.ctx, first.Session.Token, typed, false, request)
	if err != nil {
		t.Fatalf("el código de recuperación debía dar acceso: %v", err)
	}
	identity := f.resolve(entered.Session.Token)
	if f.mailCount("recovery_code_used", "ana@example.test") != 1 || f.auditCount("auth.recovery_code_used", userID) != 1 {
		t.Error("el uso de un código de recuperación debía avisarse y quedar en la bitácora")
	}
	summary, err := f.service.Summary(f.ctx, identity)
	if err != nil || summary.RecoveryCodesRemaining != RecoveryCodeCount-1 {
		t.Errorf("debían quedar %d códigos: %+v (error: %v)", RecoveryCodeCount-1, summary, err)
	}

	second := f.login("ana@example.test", testPassword, request)
	if _, err := f.service.VerifyTwoFactor(f.ctx, second.Session.Token, codes[0], false, request); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("un código de recuperación ya usado no debía aceptarse: %v", err)
	}
	if _, err := f.service.VerifyTwoFactor(f.ctx, second.Session.Token, codes[1], false, request); err != nil {
		t.Fatalf("otro código de recuperación debía aceptarse: %v", err)
	}

	// Para generar códigos nuevos hace falta el código de la app, no uno de recuperación.
	if _, err := f.service.RegenerateRecoveryCodes(f.ctx, identity, testPassword, codes[2], request); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("un código de recuperación no debía servir para generar más códigos: %v", err)
	}
	if _, err := f.service.RegenerateRecoveryCodes(f.ctx, identity, "contraseña-equivocada", f.nextCode(secret), request); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("sin la contraseña actual no se generan códigos: %v", err)
	}
	fresh, err := f.service.RegenerateRecoveryCodes(f.ctx, identity, testPassword, f.nextCode(secret), request)
	if err != nil || len(fresh) != RecoveryCodeCount {
		t.Fatalf("no se generaron los códigos nuevos: %v", err)
	}
	if f.mailCount("recovery_codes_regenerated", "ana@example.test") != 1 {
		t.Error("generar códigos nuevos debía avisarse por correo")
	}

	third := f.login("ana@example.test", testPassword, request)
	if _, err := f.service.VerifyTwoFactor(f.ctx, third.Session.Token, codes[3], false, request); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("los códigos anteriores debían dejar de valer: %v", err)
	}
	if _, err := f.service.VerifyTwoFactor(f.ctx, third.Session.Token, fresh[0], false, request); err != nil {
		t.Errorf("un código nuevo debía dar acceso: %v", err)
	}
}

// TestSecondFactorFailuresLockAccount comprueba que los fallos de contraseña y de código
// comparten el contador: tres contraseñas y dos códigos incorrectos bloquean la cuenta, y el
// acceso a medias se pierde. Las sesiones ya abiertas del usuario siguen.
func TestSecondFactorFailuresLockAccount(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	secret, _ := f.enableTwoFactor(f.login("ana@example.test", testPassword, request).Session.Identity, testPassword)
	open := f.loginWithCode("ana@example.test", testPassword, secret, false, request)

	for attempt := 0; attempt < 3; attempt++ {
		if _, err := f.service.Login(f.ctx, "ana@example.test", "contraseña-equivocada", request); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("se esperaba «credenciales incorrectas»: %v", err)
		}
	}
	pending := f.login("ana@example.test", testPassword, request)
	if _, err := f.service.VerifyTwoFactor(f.ctx, pending.Session.Token, f.wrongCode(secret), false, request); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("cuarto fallo: se esperaba «código incorrecto»: %v", err)
	}
	_, err := f.service.VerifyTwoFactor(f.ctx, pending.Session.Token, f.wrongCode(secret), false, request)
	expectLocked(t, err, "quinto fallo (código)")
	if f.mailCount("account_locked", "ana@example.test") != 1 {
		t.Error("el bloqueo debía avisarse por correo")
	}

	// El acceso a medias se cerró: ni con el código correcto se termina.
	if _, err := f.service.VerifyTwoFactor(f.ctx, pending.Session.Token, f.nextCode(secret), false, request); !errors.Is(err, ErrNotAuthenticated) {
		t.Errorf("el acceso a medias debía cerrarse con el bloqueo: %v", err)
	}
	_, err = f.service.Login(f.ctx, "ana@example.test", testPassword, request)
	expectLocked(t, err, "contraseña correcta durante el bloqueo")

	// Quien falla desde fuera no saca al usuario de la sesión que ya tenía abierta.
	f.resolve(open.Session.Token)

	f.clock.Advance(LockDuration)
	f.loginWithCode("ana@example.test", testPassword, secret, false, request)
}

// TestTwoFactorReplacement comprueba el cambio de teléfono: mientras el secreto nuevo no se
// confirme sigue valiendo el anterior; al confirmarlo, el anterior y los dispositivos
// recordados dejan de valer.
func TestTwoFactorReplacement(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	oldSecret, oldCodes := f.enableTwoFactor(f.login("ana@example.test", testPassword, request).Session.Identity, testPassword)

	remembered := f.loginWithCode("ana@example.test", testPassword, oldSecret, true, request)
	identity := f.resolve(remembered.Session.Token)
	browser := request
	browser.TrustedToken = remembered.Trusted.Token

	// Con la verificación ya activa, la contraseña sola no basta para cambiar el secreto:
	// hace falta un código vigente. Sin él no queda ningún secreto pendiente.
	if _, err := f.service.BeginTwoFactorSetup(f.ctx, identity, testPassword, "", request); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("sin código no se puede cambiar el secreto: %v", err)
	}
	if _, err := f.service.BeginTwoFactorSetup(f.ctx, identity, testPassword, f.wrongCode(oldSecret), request); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("con un código incorrecto no se puede cambiar el secreto: %v", err)
	}
	const pendingSecrets = `
		SELECT count(*)
		FROM users
		WHERE email = 'ana@example.test'
		  AND totp_pending_enc IS NOT NULL`
	if f.count(pendingSecrets) != 0 {
		t.Fatal("sin un código válido no debía quedar ningún secreto pendiente")
	}
	setup, err := f.service.BeginTwoFactorSetup(f.ctx, identity, testPassword, f.nextCode(oldSecret), request)
	if err != nil {
		t.Fatalf("no se pudo iniciar el cambio: %v", err)
	}
	// Todavía sin confirmar: el secreto anterior sigue dando acceso.
	f.loginWithCode("ana@example.test", testPassword, oldSecret, false, request)

	if _, err := f.service.ConfirmTwoFactorSetup(f.ctx, identity, f.nextCode(setup.Secret), request); err != nil {
		t.Fatalf("no se pudo confirmar el secreto nuevo: %v", err)
	}
	if f.mailCount("two_factor_enabled", "ana@example.test") != 2 {
		t.Error("el cambio de secreto debía avisarse por correo")
	}

	pending := f.login("ana@example.test", testPassword, browser)
	if !pending.TwoFactorRequired {
		t.Fatal("al cambiar el secreto debían olvidarse los dispositivos recordados")
	}
	if _, err := f.service.VerifyTwoFactor(f.ctx, pending.Session.Token, f.nextCode(oldSecret), false, request); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("el secreto anterior debía dejar de valer: %v", err)
	}
	if _, err := f.service.VerifyTwoFactor(f.ctx, pending.Session.Token, oldCodes[0], false, request); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("los códigos de recuperación anteriores debían dejar de valer: %v", err)
	}
	if _, err := f.service.VerifyTwoFactor(f.ctx, pending.Session.Token, f.nextCode(setup.Secret), false, request); err != nil {
		t.Errorf("el secreto nuevo debía dar acceso: %v", err)
	}
}

// TestDisableTwoFactor comprueba que desactivar la verificación pide contraseña y código, y
// que no se permite a quien está obligado a tenerla.
func TestDisableTwoFactor(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	clientID, userID := f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	session := f.login("ana@example.test", testPassword, request)

	if _, err := f.service.ConfirmTwoFactorSetup(f.ctx, session.Session.Identity, "123456", request); !errors.Is(err, ErrTwoFactorNotStarted) {
		t.Fatalf("no hay activación que confirmar: %v", err)
	}
	if _, err := f.service.BeginTwoFactorSetup(f.ctx, session.Session.Identity, "contraseña-equivocada", "", request); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("la activación pide la contraseña actual: %v", err)
	}
	secret, _ := f.enableTwoFactor(session.Session.Identity, testPassword)
	identity := f.resolve(session.Session.Token)

	if err := f.service.DisableTwoFactor(f.ctx, identity, testPassword, f.wrongCode(secret), request); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("con un código incorrecto no se desactiva: %v", err)
	}
	if err := f.service.DisableTwoFactor(f.ctx, identity, "contraseña-equivocada", f.nextCode(secret), request); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("sin la contraseña actual no se desactiva: %v", err)
	}

	// Si el cliente empieza a exigir dos pasos, ya no se puede desactivar aunque la identidad
	// de la sesión sea anterior al cambio.
	const setRequirement = `
		UPDATE clients
		SET require_2fa = $2
		WHERE id = $1`
	f.exec(setRequirement, clientID, true)
	if err := f.service.DisableTwoFactor(f.ctx, identity, testPassword, f.nextCode(secret), request); !errors.Is(err, ErrTwoFactorMandatory) {
		t.Fatalf("un cliente que exige dos pasos no permite desactivarlos: %v", err)
	}
	if required := f.resolve(session.Session.Token); !required.TwoFactorRequired {
		t.Error("la identidad debía reflejar que el cliente exige dos pasos")
	}
	f.exec(setRequirement, clientID, false)

	if err := f.service.DisableTwoFactor(f.ctx, identity, testPassword, f.nextCode(secret), request); err != nil {
		t.Fatalf("con contraseña y código debía desactivarse: %v", err)
	}
	summary, err := f.service.Summary(f.ctx, identity)
	if err != nil || summary.TwoFactorEnabled || summary.RecoveryCodesRemaining != 0 {
		t.Errorf("el resumen no refleja la desactivación: %+v (error: %v)", summary, err)
	}
	if f.mailCount("two_factor_disabled", "ana@example.test") != 1 || f.auditCount("auth.2fa_disabled", userID) != 1 {
		t.Error("la desactivación debía avisarse y quedar en la bitácora")
	}
	if f.login("ana@example.test", testPassword, request).TwoFactorRequired {
		t.Error("sin dos pasos ya no debía pedirse el código")
	}

	current := f.resolve(session.Session.Token)
	if err := f.service.DisableTwoFactor(f.ctx, current, testPassword, "123456", request); !errors.Is(err, ErrTwoFactorNotEnabled) {
		t.Errorf("no hay nada que desactivar: %v", err)
	}
	if _, err := f.service.RegenerateRecoveryCodes(f.ctx, current, testPassword, "123456", request); !errors.Is(err, ErrTwoFactorNotEnabled) {
		t.Errorf("sin dos pasos no hay códigos que regenerar: %v", err)
	}

	// Un superadministrador no puede desactivarla nunca.
	f.createUser(userOptions{Email: "raiz@example.test", Password: testPassword, IsSuperadmin: true})
	admin := f.login("raiz@example.test", testPassword, request)
	adminSecret, _ := f.enableTwoFactor(admin.Session.Identity, testPassword)
	adminIdentity := f.resolve(admin.Session.Token)
	if adminIdentity.MustEnableTwoFactor() {
		t.Error("con dos pasos activos el superadministrador ya cumple")
	}
	if err := f.service.DisableTwoFactor(f.ctx, adminIdentity, testPassword, f.nextCode(adminSecret), request); !errors.Is(err, ErrTwoFactorMandatory) {
		t.Errorf("un superadministrador no puede desactivar los dos pasos: %v", err)
	}
}

// TestTOTPSecretIsBoundToItsUser comprueba que el secreto cifrado de un usuario no sirve
// copiado a la fila de otro: el cifrado lo liga a su dueño.
func TestTOTPSecretIsBoundToItsUser(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, anaID := f.activeUser("ana@example.test")
	_, betoID := f.activeUser("beto@example.test")
	request := info("203.0.113.10")
	anaSecret, _ := f.enableTwoFactor(f.login("ana@example.test", testPassword, request).Session.Identity, testPassword)
	f.enableTwoFactor(f.login("beto@example.test", testPassword, request).Session.Identity, testPassword)

	const copySecret = `
		UPDATE users
		SET
			totp_secret_enc = (SELECT totp_secret_enc FROM users WHERE id = $1),
			totp_last_step = NULL
		WHERE id = $2`
	f.exec(copySecret, anaID, betoID)

	pending := f.login("beto@example.test", testPassword, request)
	result, err := f.service.VerifyTwoFactor(f.ctx, pending.Session.Token, f.nextCode(anaSecret), false, request)
	if err == nil {
		t.Fatalf("el secreto copiado de otro usuario no debía dar acceso (sesión: %q)", result.Session.Token)
	}
	if errors.Is(err, ErrInvalidCode) {
		t.Error("un secreto que no se puede abrir es una falla interna, no un código incorrecto")
	}
}

// TestSecondFactorCannotBeUsedTwiceAtOnce comprueba que un mismo código (de la app o de
// recuperación) usado a la vez en dos inicios de sesión solo vale para uno.
func TestSecondFactorCannotBeUsedTwiceAtOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	secret, recovery := f.enableTwoFactor(f.login("ana@example.test", testPassword, request).Session.Identity, testPassword)

	for _, kind := range []string{"código de la app", "código de recuperación"} {
		firstPending := f.login("ana@example.test", testPassword, request)
		secondPending := f.login("ana@example.test", testPassword, request)
		code := recovery[0]
		if kind == "código de la app" {
			code = f.nextCode(secret)
		}

		tokens := []string{firstPending.Session.Token, secondPending.Session.Token}
		failures := make([]error, len(tokens))
		var group sync.WaitGroup
		for index, token := range tokens {
			group.Add(1)
			go func(index int, token string) {
				defer group.Done()
				_, failures[index] = f.service.VerifyTwoFactor(f.ctx, token, code, false, request)
			}(index, token)
		}
		group.Wait()

		accepted := 0
		for _, err := range failures {
			switch {
			case err == nil:
				accepted++
			case !errors.Is(err, ErrInvalidCode):
				t.Errorf("%s: respuesta inesperada: %v", kind, err)
			}
		}
		if accepted != 1 {
			t.Errorf("%s: se aceptó %d veces y debía aceptarse exactamente una", kind, accepted)
		}
	}
}

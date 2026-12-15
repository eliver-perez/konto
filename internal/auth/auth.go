// Package auth es el núcleo de acceso de Konto (sección 5 de la especificación): contraseñas,
// sesiones, verificación en dos pasos, dispositivos recordados, límites de intentos,
// invitaciones y restablecimiento de contraseña.
//
// El paquete trabaja con dos alcances (D-029):
//
//   - de plataforma (db.InPlatform) mientras todavía no hay una sesión completa: iniciar
//     sesión, resolver la cookie, aceptar una invitación y restablecer la contraseña. Ahí el
//     acceso ocurre antes de saber quién es el usuario, y cada consulta filtra por el usuario
//     concreto;
//   - del usuario (Identity.Scope) en todo lo que se hace con la sesión ya abierta, que es Mi
//     cuenta: la base solo deja ver y cambiar las credenciales del propio usuario.
//
// Es el único paquete que lee los hash de contraseñas, los secretos TOTP y los tokens.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/seal"
)

// Tiempos y límites del acceso (secciones 5.1 a 5.4 y 6.3).
const (
	// SessionIdleTimeout cierra una sesión que lleva este tiempo sin actividad.
	SessionIdleTimeout = 12 * time.Hour
	// SessionMaxLifetime es la vida máxima de una sesión, con o sin actividad.
	SessionMaxLifetime = 30 * 24 * time.Hour
	// PendingSessionLifetime es el tiempo para escribir el código de dos pasos después de la
	// contraseña.
	PendingSessionLifetime = 10 * time.Minute
	// TrustedDeviceLifetime es lo que dura «recordar este dispositivo».
	TrustedDeviceLifetime = 90 * 24 * time.Hour
	// InvitationLifetime es la validez del enlace de invitación.
	InvitationLifetime = 48 * time.Hour
	// PasswordResetLifetime es la validez del enlace para restablecer la contraseña.
	PasswordResetLifetime = 30 * time.Minute

	// MaxFailedAttempts es el número de intentos fallidos seguidos (de contraseña o de código)
	// que bloquea la cuenta.
	MaxFailedAttempts = 5
	// LockDuration es lo que dura el bloqueo de la cuenta.
	LockDuration = 15 * time.Minute
	// IPAttemptLimit es el máximo de intentos de acceso por dirección IP dentro de AttemptWindow.
	IPAttemptLimit = 20
	// AttemptWindow es la ventana de tiempo de los límites de intentos.
	AttemptWindow = 15 * time.Minute
	// ResetRequestLimit es el máximo de correos de restablecimiento por cuenta dentro de AttemptWindow.
	ResetRequestLimit = 3

	// sessionTouchInterval es cada cuánto, como mucho, se actualiza el último uso de una
	// sesión: evita una escritura en la base por cada petición.
	sessionTouchInterval = time.Minute
)

// Tipos de enlace de un solo uso (columna kind de auth_tokens).
const (
	TokenInvitation    = "invitation"
	TokenPasswordReset = "password_reset"
)

// Estados de un usuario (columna status de users).
const (
	StatusInvited  = "invited"
	StatusActive   = "active"
	StatusDisabled = "disabled"
)

// Errores del acceso. El paquete httpapi los convierte en respuestas; sus mensajes están en
// español y se pueden mostrar al usuario.
var (
	// ErrInvalidCredentials no distingue entre «el correo no existe» y «la contraseña no
	// coincide», para no revelar qué correos están registrados.
	ErrInvalidCredentials = errors.New("El correo o la contraseña no son correctos.")
	// ErrTooManyAttempts es el límite por dirección IP.
	ErrTooManyAttempts = errors.New("Demasiados intentos desde tu conexión. Espera unos minutos e inténtalo de nuevo.")
	// ErrAccountDisabled solo se devuelve cuando la contraseña fue correcta.
	ErrAccountDisabled = errors.New("Tu cuenta está desactivada. Pide ayuda al administrador.")
	// ErrClientSuspended solo se devuelve cuando la contraseña fue correcta.
	ErrClientSuspended = errors.New("El acceso de tu organización está suspendido. Pide ayuda al administrador.")
	// ErrInvalidCode es un código de dos pasos (o de recuperación) incorrecto.
	ErrInvalidCode = errors.New("El código no es correcto.")
	// ErrNotAuthenticated es la falta de una sesión válida.
	ErrNotAuthenticated = errors.New("Tu sesión terminó. Inicia sesión de nuevo.")
	// ErrInvalidToken es un enlace de un solo uso que no existe, ya se usó o venció.
	ErrInvalidToken = errors.New("El enlace no es válido o ya venció. Pide uno nuevo.")
	// ErrWrongPassword es la contraseña actual incorrecta al confirmar un cambio en Mi cuenta.
	ErrWrongPassword = errors.New("La contraseña actual no es correcta.")
	// ErrTwoFactorNotEnabled indica que la operación necesita la verificación en dos pasos activa.
	ErrTwoFactorNotEnabled = errors.New("La verificación en dos pasos no está activada.")
	// ErrTwoFactorNotStarted indica que no hay una activación en curso que confirmar.
	ErrTwoFactorNotStarted = errors.New("Primero inicia la activación de la verificación en dos pasos.")
	// ErrTwoFactorMandatory indica que el usuario no puede desactivar la verificación en dos pasos.
	ErrTwoFactorMandatory = errors.New("Tu cuenta debe tener activa la verificación en dos pasos: no se puede desactivar.")
	// ErrNotFound indica que el elemento pedido no existe o no es del usuario.
	ErrNotFound = errors.New("No se encontró el elemento.")
	// ErrBusy indica que hay demasiadas contraseñas esperando a verificarse: se rechaza la
	// petición en lugar de dejarla en una fila sin fin (ver Hasher).
	ErrBusy = errors.New("Konto está atendiendo muchas solicitudes. Inténtalo de nuevo en unos segundos.")
)

// LockedError es el error de una cuenta bloqueada por intentos fallidos.
type LockedError struct {
	// Until es el momento en que termina el bloqueo.
	Until time.Time
	// SessionClosed indica que la sesión con la que se hizo la petición quedó cerrada: pasa
	// cuando el bloqueo se produjo dentro de una sesión abierta (se cierran todas) y en el
	// acceso a medias, que nunca sobrevive a un bloqueo. Es falso cuando alguien bloqueó la
	// cuenta desde fuera y el usuario sigue con su sesión: no hay que quitarle sus cookies.
	SessionClosed bool
}

// Error devuelve el mensaje para el usuario.
func (err *LockedError) Error() string {
	return "Tu cuenta está bloqueada por varios intentos fallidos. Inténtalo de nuevo en unos minutos."
}

// RequestInfo son los datos de la petición HTTP que le interesan al acceso.
type RequestInfo struct {
	// IP es la dirección del cliente (ya resuelta con los proxies de confianza).
	IP netip.Addr
	// UserAgent es el encabezado User-Agent.
	UserAgent string
	// TrustedToken es el valor de la cookie konto_trusted, si viene.
	TrustedToken string
	// DeviceToken es el valor de la cookie konto_device, si viene.
	DeviceToken string
}

// ipText devuelve la dirección IP como texto, o vacío si no se conoce.
func (info RequestInfo) ipText() string {
	if !info.IP.IsValid() {
		return ""
	}
	return info.IP.Unmap().String()
}

// ipValue devuelve la dirección IP para una columna inet, o NULL si no se conoce.
func (info RequestInfo) ipValue() any {
	if !info.IP.IsValid() {
		return nil
	}
	return info.IP.Unmap()
}

// Identity es el usuario de una sesión válida. Es lo que el resto de la aplicación sabe de
// quien hace una petición.
type Identity struct {
	// SessionID es el identificador de la sesión (no es el token de la cookie).
	SessionID string
	// UserID, Email y Name identifican al usuario.
	UserID string
	Email  string
	Name   string
	// ClientID y ClientName son su cliente. Vacíos para un superadministrador sin cliente.
	ClientID   string
	ClientName string
	// ClientTimezone es la zona horaria de su cliente. Vacía si no tiene cliente.
	ClientTimezone string
	// IsSuperadmin dice si es superadministrador de la plataforma.
	IsSuperadmin bool
	// IsClientOwner dice si es el titular de su cliente.
	IsClientOwner bool
	// TwoFactorEnabled dice si tiene activa la verificación en dos pasos.
	TwoFactorEnabled bool
	// TwoFactorRequired dice si está obligado a tenerla: los superadministradores siempre, y
	// los usuarios de un cliente que la exige.
	TwoFactorRequired bool
	// PendingTwoFactor es verdadero entre la contraseña correcta y el código: la sesión
	// todavía no da acceso a nada más que a enviar el código.
	PendingTwoFactor bool
	// CSRFToken es el valor que deben traer las peticiones que modifican datos.
	CSRFToken string
}

// MustEnableTwoFactor dice si el usuario tiene que activar la verificación en dos pasos
// antes de seguir usando la aplicación.
func (identity Identity) MustEnableTwoFactor() bool {
	return identity.TwoFactorRequired && !identity.TwoFactorEnabled
}

// Scope es el alcance con el que se atienden las peticiones de este usuario: el de su cliente
// y, dentro de él, el del propio usuario (db.UserScope).
func (identity Identity) Scope() db.Scope {
	return db.UserScope(identity.ClientID, identity.UserID)
}

// Options son las dependencias y los ajustes del servicio de acceso.
type Options struct {
	// Database es la conexión con la que trabaja el servicio.
	Database *db.DB
	// DataKey es la llave maestra (KONTO_DATA_KEY): con ella se cifran los secretos TOTP.
	DataKey []byte
	// Mail es la cola de correo en la que se dejan los avisos del acceso.
	Mail *notify.Queue
	// PublicURL es la dirección pública de Konto, para armar los enlaces de los correos.
	PublicURL string
	// Issuer es el nombre que muestran las apps autenticadoras. Vacío usa «Konto».
	Issuer string
	// HashParams son los parámetros de Argon2id. El valor cero usa DefaultHashParams.
	HashParams HashParams
	// Clock devuelve la hora actual. Nil usa time.Now; las pruebas ponen un reloj propio.
	Clock func() time.Time
}

// Service es el servicio de acceso.
type Service struct {
	database  *db.DB
	box       *seal.Box
	mail      *notify.Queue
	hasher    *Hasher
	publicURL string
	issuer    string
	clock     func() time.Time
}

// NewService crea el servicio de acceso.
func NewService(options Options) (*Service, error) {
	if options.Database == nil {
		return nil, errors.New("acceso: falta la conexión a la base")
	}
	if options.PublicURL == "" {
		return nil, errors.New("acceso: falta la dirección pública (KONTO_PUBLIC_URL)")
	}
	if options.Mail == nil {
		return nil, errors.New("acceso: falta la cola de correo")
	}
	box, err := seal.New(options.DataKey, "totp")
	if err != nil {
		return nil, fmt.Errorf("acceso: %w", err)
	}
	params := options.HashParams
	if params == (HashParams{}) {
		params = DefaultHashParams
	}
	issuer := options.Issuer
	if issuer == "" {
		issuer = "Konto"
	}
	clock := options.Clock
	if clock == nil {
		clock = time.Now
	}
	return &Service{
		database:  options.Database,
		box:       box,
		mail:      options.Mail,
		hasher:    NewHasher(params),
		publicURL: strings.TrimRight(options.PublicURL, "/"),
		issuer:    issuer,
		clock:     clock,
	}, nil
}

// inAccount ejecuta work en una transacción con el alcance del usuario de la sesión. Lo usan
// todas las operaciones de Mi cuenta: aunque una consulta olvidara filtrar por usuario, la
// base no la dejaría tocar las credenciales de nadie más.
func (service *Service) inAccount(ctx context.Context, identity Identity, work func(tx pgx.Tx) error) error {
	return service.database.InUser(ctx, identity.ClientID, identity.UserID, work)
}

// now devuelve la hora actual en UTC, con la precisión de PostgreSQL (microsegundos), para
// que una fecha guardada y vuelta a leer sea idéntica a la que se calculó.
func (service *Service) now() time.Time {
	return service.clock().UTC().Truncate(time.Microsecond)
}

// NormalizeEmail deja un correo en la forma en que se guarda y se busca: sin espacios
// alrededor y en minúsculas.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// MaxEmailLength es el largo máximo de un correo (RFC 5321).
const MaxEmailLength = 254

// ValidEmail dice si un texto ya normalizado tiene forma de correo: «alguien@dominio.algo»,
// en caracteres ASCII visibles, sin espacios ni comillas. No comprueba que el buzón exista.
//
// Es la misma regla al dar de alta un usuario y al iniciar sesión: lo que no la cumple no
// puede ser el correo de ninguna cuenta. Por ahora no se admiten correos con caracteres
// fuera de ASCII (dominios internacionalizados), que además necesitarían otro modo de envío.
func ValidEmail(email string) bool {
	if email == "" || len(email) > MaxEmailLength {
		return false
	}
	for index := 0; index < len(email); index++ {
		character := email[index]
		if character <= ' ' || character >= 0x7f || strings.IndexByte(`"(),:;<>[\]`, character) >= 0 {
			return false
		}
	}
	at := strings.IndexByte(email, '@')
	if at <= 0 || at != strings.LastIndexByte(email, '@') {
		return false
	}
	local, domain := email[:at], email[at+1:]
	if len(local) > 64 || strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return false
	}
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return false
	}
	// La misma comprobación que hace la cola de correo antes de aceptar un destinatario.
	parsed, err := mail.ParseAddress(email)
	return err == nil && parsed.Address == email
}

// InvitationLink arma el enlace de invitación con su token, a partir de la dirección pública
// de Konto. El token va en el fragmento de la dirección (después de #), que el navegador no
// manda al servidor: así no queda en los registros de Nginx.
func InvitationLink(publicURL string, token string) string {
	return strings.TrimRight(publicURL, "/") + "/invitacion#token=" + token
}

// PasswordResetLink arma el enlace para restablecer la contraseña. Igual que la invitación,
// lleva el token en el fragmento.
func PasswordResetLink(publicURL string, token string) string {
	return strings.TrimRight(publicURL, "/") + "/restablecer#token=" + token
}

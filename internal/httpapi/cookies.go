package httpapi

import (
	"net/http"
	"time"

	"github.com/eliver-perez/konto/internal/auth"
)

// Cookies de Konto (secciones 5.2 y 5.4). Ninguna es legible desde JavaScript.
const (
	// sessionCookie lleva el token de la sesión.
	sessionCookie = "konto_session"
	// trustedCookie lleva el token de «recordar este dispositivo»: mientras valga, en este
	// navegador no se pide el código de dos pasos.
	trustedCookie = "konto_trusted"
	// deviceCookie marca un navegador desde el que el usuario ya entró, para avisarle por
	// correo solo cuando entra desde uno nuevo.
	deviceCookie = "konto_device"
)

// hostPrefix es el prefijo que llevan los nombres de las cookies fuera de desarrollo. Con
// él, el navegador solo acepta la cookie si la pone este mismo dominio por HTTPS, con Path=/
// y sin atributo Domain: otro sitio del mismo dominio principal (otro subdominio) no puede
// plantarle a Konto una sesión ajena.
const hostPrefix = "__Host-"

// deviceCookieLifetime es lo que dura la marca de navegador conocido. Es el máximo que los
// navegadores aceptan para una cookie (400 días).
const deviceCookieLifetime = 400 * 24 * time.Hour

// cookieName devuelve el nombre real de una cookie: con el prefijo __Host- fuera de
// desarrollo. En desarrollo no se puede usar porque exige HTTPS.
func (server *Server) cookieName(name string) string {
	if server.development {
		return name
	}
	return hostPrefix + name
}

// cookieValue devuelve el valor de una cookie de la petición, o vacío si no viene.
func (server *Server) cookieValue(r *http.Request, name string) string {
	cookie, err := r.Cookie(server.cookieName(name))
	if err != nil {
		return ""
	}
	return cookie.Value
}

// setCookie entrega una cookie al navegador con los atributos de la sección 5.2: HttpOnly,
// Secure (fuera de desarrollo), SameSite=Lax y Path=/.
func (server *Server) setCookie(w http.ResponseWriter, name string, value string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     server.cookieName(name),
		Value:    value,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   !server.development,
		SameSite: http.SameSiteLaxMode,
	})
}

// clearCookie le pide al navegador que borre una cookie.
func (server *Server) clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     server.cookieName(name),
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		Secure:   !server.development,
		SameSite: http.SameSiteLaxMode,
	})
}

// forgetSessionCookie borra la cookie de sesión del navegador si la petición traía una.
func (server *Server) forgetSessionCookie(w http.ResponseWriter, r *http.Request) {
	if server.cookieValue(r, sessionCookie) != "" {
		server.clearCookie(w, sessionCookie)
	}
}

// startSession entrega al navegador las cookies de un acceso que salió bien: la sesión y,
// si corresponde, la marca de navegador conocido y la de dispositivo recordado.
//
// previous es la sesión que traía el navegador, si traía una. Como su cookie se va a
// reemplazar, se cierra: de otro modo quedaría abierta sin que nadie pudiera cerrarla.
func (server *Server) startSession(w http.ResponseWriter, r *http.Request, result auth.LoginResult, previous *sessionState) {
	if previous != nil && previous.identity.SessionID != result.Session.Identity.SessionID {
		if err := server.access.Logout(r.Context(), previous.identity, server.requestInfo(r)); err != nil {
			// El acceso nuevo ya quedó hecho; la sesión anterior vence sola por inactividad.
			server.logger.Warn("no se pudo cerrar la sesión anterior del navegador",
				"request_id", requestIDFrom(r.Context()),
				"error", err,
			)
		}
	}
	server.setCookie(w, sessionCookie, result.Session.Token, result.Session.Expires)
	if result.DeviceToken != "" {
		server.setCookie(w, deviceCookie, result.DeviceToken, server.clock().Add(deviceCookieLifetime))
	}
	if result.Trusted != nil {
		server.setCookie(w, trustedCookie, result.Trusted.Token, result.Trusted.Expires)
	}
}

package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/platform"
)

// contextKey es el tipo de las llaves con las que este paquete guarda datos en el contexto
// de una petición. Al ser un tipo propio, no choca con las llaves de otros paquetes.
type contextKey int

const (
	// requestIDKey guarda el identificador de la petición.
	requestIDKey contextKey = iota
	// clientIPKey guarda la dirección IP del cliente.
	clientIPKey
)

// csrfHeader es el encabezado donde el frontend manda el token CSRF de su sesión.
const csrfHeader = "X-CSRF-Token"

// contentSecurityPolicy es la política de contenido de todas las respuestas: todo sale del
// propio Konto. No se permiten scripts ni estilos en línea ni de otros dominios; las imágenes
// «data:» son para el código QR de la verificación en dos pasos.
const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self'; " +
	"img-src 'self' data:; " +
	"font-src 'self'; " +
	"connect-src 'self'; " +
	"manifest-src 'self'; " +
	"object-src 'none'; " +
	"base-uri 'self'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// permissionsPolicy apaga las funciones del navegador que Konto no usa.
const permissionsPolicy = "accelerometer=(), bluetooth=(), browsing-topics=(), camera=(), " +
	"display-capture=(), geolocation=(), gyroscope=(), hid=(), magnetometer=(), " +
	"microphone=(), midi=(), payment=(), serial=(), usb=()"

// strictTransportSecurity obliga al navegador a usar HTTPS con Konto durante un año. No
// lleva includeSubDomains: Konto no decide por otros sitios del mismo dominio.
const strictTransportSecurity = "max-age=31536000"

// statusRecorder envuelve la respuesta para saber qué estado se envió y si ya empezó a
// escribirse.
type statusRecorder struct {
	http.ResponseWriter
	status  int
	started bool
}

// WriteHeader anota el estado y lo envía.
func (recorder *statusRecorder) WriteHeader(status int) {
	if !recorder.started {
		recorder.status = status
		recorder.started = true
	}
	recorder.ResponseWriter.WriteHeader(status)
}

// Write anota que la respuesta ya empezó y escribe los datos.
func (recorder *statusRecorder) Write(data []byte) (int, error) {
	recorder.started = true
	return recorder.ResponseWriter.Write(data)
}

// Unwrap devuelve la respuesta original, para http.ResponseController.
func (recorder *statusRecorder) Unwrap() http.ResponseWriter {
	return recorder.ResponseWriter
}

// newRequestID genera el identificador de una petición: 16 caracteres hexadecimales al azar.
func newRequestID() string {
	var raw [8]byte
	// crypto/rand no falla en los sistemas donde corre Konto; si fallara, el programa se detiene.
	if _, err := rand.Read(raw[:]); err != nil {
		panic("httpapi: no hay fuente de números aleatorios: " + err.Error())
	}
	return hex.EncodeToString(raw[:])
}

// requestIDFrom devuelve el identificador de la petición, o vacío si no hay.
func requestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// clientIPFrom devuelve la dirección IP del cliente de la petición. Si no se pudo
// determinar, devuelve la dirección cero (no válida).
func clientIPFrom(ctx context.Context) netip.Addr {
	address, _ := ctx.Value(clientIPKey).(netip.Addr)
	return address
}

// requestLog es la capa más externa: le pone identificador a la petición, resuelve la
// dirección IP del cliente y, al terminar, anota la petición en el registro.
//
// Solo se anota la ruta, nunca los parámetros ni los encabezados: así no llegan al registro
// cookies ni tokens.
func (server *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		requestID := newRequestID()
		ip := server.clientIP(r)

		ctx := context.WithValue(r.Context(), requestIDKey, requestID)
		ctx = context.WithValue(ctx, clientIPKey, ip)
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		recorder.Header().Set("X-Request-Id", requestID)

		next.ServeHTTP(recorder, r.WithContext(ctx))

		// Los archivos del frontend son muchos y no dicen nada: solo se anotan al depurar.
		level := slog.LevelDebug
		if isAPIPath(r.URL.Path) {
			level = slog.LevelInfo
		}
		server.logger.Log(ctx, level, "petición",
			"request_id", requestID,
			"method", r.Method,
			"path", r.URL.Path,
			"status", recorder.status,
			"duration_ms", time.Since(started).Milliseconds(),
			"ip", ipText(ip),
		)
	})
}

// isAPIPath dice si la ruta pertenece a la API.
func isAPIPath(path string) bool {
	return strings.HasPrefix(path, "/api/")
}

// ipText devuelve la dirección como texto, o vacío si no es válida.
func ipText(address netip.Addr) string {
	if !address.IsValid() {
		return ""
	}
	return address.String()
}

// securityHeaders pone en todas las respuestas los encabezados de seguridad de la sección 5.5.
func (server *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", contentSecurityPolicy)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "same-origin")
		header.Set("Permissions-Policy", permissionsPolicy)
		header.Set("X-Frame-Options", "DENY")
		header.Set("Cross-Origin-Opener-Policy", "same-origin")
		header.Set("Cross-Origin-Resource-Policy", "same-origin")
		// En desarrollo se trabaja por HTTP: el navegador no debe recordar que este dominio
		// (localhost) exige HTTPS.
		if !server.development {
			header.Set("Strict-Transport-Security", strictTransportSecurity)
		}
		next.ServeHTTP(w, r)
	})
}

// recoverer evita que un error de programación (un pánico) tire la conexión sin respuesta:
// lo anota con su traza y responde 500 con el formato de la API.
func (server *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}
			// http.ErrAbortHandler es la forma acordada de cortar una respuesta: se respeta.
			if failure, ok := recovered.(error); ok && errors.Is(failure, http.ErrAbortHandler) {
				panic(recovered)
			}
			requestID := requestIDFrom(r.Context())
			server.logger.Error("pánico al atender una petición",
				"request_id", requestID,
				"method", r.Method,
				"path", r.URL.Path,
				"panic", fmt.Sprint(recovered),
				"stack", string(debug.Stack()),
			)
			// Si la respuesta ya había empezado no se puede cambiar por otra.
			if recorder, ok := w.(*statusRecorder); ok && recorder.started {
				return
			}
			writeJSON(w, http.StatusInternalServerError, errorBody{Error: errorDetail{
				Code:      codeInternal,
				Message:   "Ocurrió un error inesperado. Inténtalo de nuevo.",
				RequestID: requestID,
			}})
		}()
		next.ServeHTTP(w, r)
	})
}

// apiGate es la entrada de todas las rutas de la API: prohíbe guardar las respuestas en
// caché y rechaza las peticiones que modifican datos si no vienen del propio Konto.
func (server *Server) apiGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !isSafeMethod(r.Method) && !server.originAllowed(r) {
			writeError(w, http.StatusForbidden, codeOrigin, "La petición no viene de Konto.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isSafeMethod dice si el método HTTP es de solo lectura.
func isSafeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

// originAllowed dice si una petición que modifica datos viene de una página de Konto.
//
// Es la primera defensa contra peticiones armadas desde otros sitios (CSRF), antes del token
// de la sesión, y la única en las rutas que todavía no tienen sesión, como el inicio de
// sesión. Los navegadores mandan Origin en toda petición POST, PATCH o DELETE; si no viene,
// solo se acepta lo que el propio navegador declara como de la misma procedencia.
func (server *Server) originAllowed(r *http.Request) bool {
	origin := strings.ToLower(r.Header.Get("Origin"))
	if origin == "" {
		return r.Header.Get("Sec-Fetch-Site") == "same-origin"
	}
	if origin == server.origin {
		return true
	}
	return server.development && isLocalOrigin(origin)
}

// isLocalOrigin dice si el origen es un servidor de esta misma máquina por HTTP, con
// cualquier puerto. En desarrollo el frontend lo sirve Vite en otro puerto que la API.
func isLocalOrigin(origin string) bool {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme != "http" {
		return false
	}
	switch parsed.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	default:
		return false
	}
}

// clientIP devuelve la dirección IP de quien hace la petición.
//
// Normalmente es la del otro extremo de la conexión. Solo cuando ese extremo es un proxy de
// confianza (Nginx en la misma máquina) se lee X-Forwarded-For, de derecha a izquierda,
// hasta la primera dirección que no es de un proxy de confianza: lo que esté más a la
// izquierda lo pudo escribir cualquiera.
func (server *Server) clientIP(r *http.Request) netip.Addr {
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	address := cleanAddress(remote.Addr())
	if !server.isTrustedProxy(address) {
		return address
	}
	forwarded := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for index := len(forwarded) - 1; index >= 0; index-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(forwarded[index]))
		if err != nil {
			// Un valor que no es una dirección corta la cadena: se queda la última confiable.
			break
		}
		address = cleanAddress(hop)
		if !server.isTrustedProxy(address) {
			break
		}
	}
	return address
}

// cleanAddress deja una dirección en su forma simple: IPv4 aunque venga envuelta en IPv6 y
// sin zona.
func cleanAddress(address netip.Addr) netip.Addr {
	return address.Unmap().WithZone("")
}

// isTrustedProxy dice si la dirección es de un proxy de confianza.
func (server *Server) isTrustedProxy(address netip.Addr) bool {
	for _, prefix := range server.trustedProxies {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}

// sessionState es la sesión de una petición, ya comprobada.
type sessionState struct {
	// identity es el usuario de la sesión.
	identity auth.Identity
	// token es el valor de la cookie de sesión.
	token string
}

// sessionHandler es un manejador que exige sesión: recibe la sesión ya comprobada por su guardia.
type sessionHandler func(w http.ResponseWriter, r *http.Request, session sessionState)

// requestInfo junta los datos de la petición que le interesan al servicio de acceso.
func (server *Server) requestInfo(r *http.Request) auth.RequestInfo {
	return auth.RequestInfo{
		IP:           clientIPFrom(r.Context()),
		UserAgent:    r.UserAgent(),
		TrustedToken: server.cookieValue(r, trustedCookie),
		DeviceToken:  server.cookieValue(r, deviceCookie),
	}
}

// actor devuelve al superadministrador de la sesión como autor de una operación del panel.
func (server *Server) actor(r *http.Request, session sessionState) platform.Actor {
	return platform.Actor{
		UserID: session.identity.UserID,
		IP:     clientIPFrom(r.Context()),
	}
}

// readSession resuelve la cookie de sesión de la petición. Devuelve nil si no trae una
// sesión válida (no hay cookie, la sesión venció o se cerró).
func (server *Server) readSession(r *http.Request) (*sessionState, error) {
	token := server.cookieValue(r, sessionCookie)
	if token == "" {
		return nil, nil
	}
	identity, err := server.access.ResolveSession(r.Context(), token, server.requestInfo(r))
	if errors.Is(err, auth.ErrNotAuthenticated) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sessionState{identity: identity, token: token}, nil
}

// validCSRF dice si la petición trae el token CSRF de la sesión. La comparación tarda lo
// mismo acierte o no, para que no se pueda adivinar el token midiendo tiempos.
func validCSRF(r *http.Request, token string) bool {
	sent := r.Header.Get(csrfHeader)
	if token == "" || sent == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(sent), []byte(token)) == 1
}

// requireSession comprueba que la petición trae una sesión del tipo pedido (intermedia o
// completa) y, si modifica datos, el token CSRF. Si algo falta escribe el error y devuelve false.
func (server *Server) requireSession(w http.ResponseWriter, r *http.Request, wantPending bool) (sessionState, bool) {
	session, err := server.readSession(r)
	if err != nil {
		server.writeInternalError(w, r, err)
		return sessionState{}, false
	}
	if session == nil {
		// La cookie ya no sirve: se le quita al navegador para que deje de mandarla.
		server.forgetSessionCookie(w, r)
		writeError(w, http.StatusUnauthorized, codeNotAuthenticated, "Inicia sesión para continuar.")
		return sessionState{}, false
	}
	if session.identity.PendingTwoFactor != wantPending {
		writeError(w, http.StatusUnauthorized, codeNotAuthenticated, "Inicia sesión para continuar.")
		return sessionState{}, false
	}
	if !isSafeMethod(r.Method) && !validCSRF(r, session.identity.CSRFToken) {
		writeError(w, http.StatusForbidden, codeCSRF, "La petición no es válida. Recarga la página e inténtalo de nuevo.")
		return sessionState{}, false
	}
	return *session, true
}

// pending es la guardia del segundo paso del inicio de sesión: exige la sesión intermedia
// que se entrega después de la contraseña correcta.
func (server *Server) pending(next sessionHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := server.requireSession(w, r, true)
		if !ok {
			return
		}
		next(w, r, session)
	}
}

// account es la guardia de Mi cuenta: exige una sesión completa.
//
// Deja pasar a quien está obligado a activar la verificación en dos pasos y todavía no lo
// hace, porque es aquí donde se activa. Las rutas de la aplicación (espacios, movimientos y
// lo demás de las siguientes etapas) NO deben usar esta guardia: necesitan una que además
// niegue el paso con two_factor_setup_required mientras identity.MustEnableTwoFactor().
func (server *Server) account(next sessionHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := server.requireSession(w, r, false)
		if !ok {
			return
		}
		next(w, r, session)
	}
}

// admin es la guardia del panel: exige ser superadministrador y tener activa la
// verificación en dos pasos (sección 5.4).
func (server *Server) admin(next sessionHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := server.requireSession(w, r, false)
		if !ok {
			return
		}
		if !session.identity.IsSuperadmin {
			writeError(w, http.StatusForbidden, codeForbidden, "No tienes permiso para entrar a esta sección.")
			return
		}
		if !session.identity.TwoFactorEnabled {
			writeError(w, http.StatusForbidden, codeTwoFactorSetup, "Activa la verificación en dos pasos para usar el panel.")
			return
		}
		next(w, r, session)
	}
}

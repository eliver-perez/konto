package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// maxBodyBytes es el tamaño máximo del cuerpo de una petición a la API. Todas las peticiones
// de esta etapa son formularios pequeños en JSON.
const maxBodyBytes = 64 * 1024

// Códigos de error de la API (campo "code"). El frontend decide qué hacer con ellos; el
// mensaje en español es para mostrarlo.
const (
	codeValidation        = "validation_failed"
	codeInvalidJSON       = "invalid_json"
	codeBodyTooLarge      = "body_too_large"
	codeUnsupportedMedia  = "unsupported_media_type"
	codeNotFound          = "not_found"
	codeNotAuthenticated  = "not_authenticated"
	codeForbidden         = "forbidden"
	codeCSRF              = "csrf_failed"
	codeOrigin            = "origin_not_allowed"
	codeInvalidCredential = "invalid_credentials"
	codeTooManyAttempts   = "too_many_attempts"
	codeDailyLimit        = "daily_limit"
	codeAccountLocked     = "account_locked"
	codeAccountDisabled   = "account_disabled"
	codeClientSuspended   = "client_suspended"
	codeInvalidCode       = "invalid_code"
	codeInvalidLink       = "invalid_link"
	codeWrongPassword     = "wrong_password"
	codeTwoFactorSetup    = "two_factor_setup_required"
	codeTwoFactorState    = "two_factor_state"
	codeTwoFactorRequired = "two_factor_mandatory"
	codeConflict          = "conflict"
	codeSpaceArchived     = "space_archived"
	codeOwnAccount        = "own_account"
	codeInvalidCursor     = "invalid_cursor"
	codeUnavailable       = "unavailable"
	codeInternal          = "internal_error"
)

// busyRetrySeconds es lo que se le pide esperar al navegador cuando el servidor rechaza una
// petición por tener demasiadas contraseñas en fila para verificarse.
const busyRetrySeconds = 5

// errorBody es el formato único de los errores de la API (sección 3.6):
//
//	{"error": {"code": "...", "message": "mensaje en español", "fields": {...}}}
type errorBody struct {
	Error errorDetail `json:"error"`
}

// errorDetail es el contenido de un error de la API.
type errorDetail struct {
	// Code identifica el tipo de error para el frontend.
	Code string `json:"code"`
	// Message es el mensaje en español, listo para mostrarse.
	Message string `json:"message"`
	// Fields trae, cuando aplica, el mensaje de cada campo con problema.
	Fields map[string]string `json:"fields,omitempty"`
	// RetryAfter es, en los bloqueos y los topes, cuántos segundos faltan para poder reintentar.
	RetryAfter int `json:"retry_after,omitempty"`
	// SessionClosed avisa, en un bloqueo, que la sesión del navegador quedó cerrada: el
	// frontend tiene que mandar al usuario al inicio de sesión.
	SessionClosed bool `json:"session_closed,omitempty"`
	// RequestID identifica la petición en los registros del servidor (solo en errores internos).
	RequestID string `json:"request_id,omitempty"`
}

// writeJSON escribe una respuesta JSON con el estado indicado.
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	// Si la conexión se cortó no hay a quién avisarle: el error se ignora.
	_ = json.NewEncoder(w).Encode(value)
}

// writeNoContent responde 204: la operación salió bien y no hay nada que devolver.
func writeNoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// writeError escribe un error de la API con el formato único.
func writeError(w http.ResponseWriter, status int, code string, message string) {
	writeJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}

// writeFieldErrors escribe un error de validación con el mensaje de cada campo.
func writeFieldErrors(w http.ResponseWriter, fields map[string]string) {
	writeJSON(w, http.StatusBadRequest, errorBody{Error: errorDetail{
		Code:    codeValidation,
		Message: "Revisa los datos marcados.",
		Fields:  fields,
	}})
}

// writeFieldError escribe un error de validación de un solo campo. El mensaje general es el
// del propio campo, para las pantallas que solo muestran uno.
func writeFieldError(w http.ResponseWriter, code string, field string, message string) {
	writeJSON(w, http.StatusBadRequest, errorBody{Error: errorDetail{
		Code:    code,
		Message: message,
		Fields:  map[string]string{field: message},
	}})
}

// decodeJSON lee el cuerpo de una petición como JSON sobre destination. Es estricto: el
// cuerpo debe venir como application/json, sin campos desconocidos y sin nada después del
// objeto. Si algo falla escribe el error y devuelve false.
func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	return decodeJSONLimit(w, r, destination, maxBodyBytes)
}

// decodeJSONLimit es decodeJSON con otro tamaño máximo del cuerpo, para las pocas peticiones
// que llevan más de 64 KB (las reglas de un perfil de lectura).
func decodeJSONLimit(w http.ResponseWriter, r *http.Request, destination any, limit int64) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, codeUnsupportedMedia, "La petición debe enviarse como application/json.")
		return false
	}
	body := http.MaxBytesReader(w, r.Body, limit)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, codeBodyTooLarge, "La petición es demasiado grande.")
			return false
		}
		writeError(w, http.StatusBadRequest, codeInvalidJSON, "Los datos enviados no tienen el formato esperado.")
		return false
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, codeInvalidJSON, "Los datos enviados no tienen el formato esperado.")
		return false
	}
	return true
}

// passwordField indica, para un error de contraseña, a qué campo del formulario corresponde.
type passwordField struct {
	// policy es el campo de la contraseña nueva (la que debe cumplir las reglas).
	policy string
	// current es el campo de la contraseña actual (la que se confirma).
	current string
}

// writeServiceError convierte un error de los servicios (acceso, plataforma, espacios,
// bitácora) en la respuesta HTTP que le corresponde. fields dice a qué campos del formulario se ligan los
// errores de contraseña. Lo que no reconoce es una falla interna: se registra con el
// identificador de la petición y al usuario se le da un mensaje genérico.
func (server *Server) writeServiceError(w http.ResponseWriter, r *http.Request, err error, fields passwordField) {
	var (
		locked     *auth.LockedError
		policy     *auth.PolicyError
		validation *platform.ValidationError
		conflict   *platform.ConflictError
		limit      *platform.LimitError
	)
	switch {
	case errors.As(err, &locked):
		seconds := int(locked.Until.Sub(server.clock()).Round(time.Second) / time.Second)
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeJSON(w, http.StatusTooManyRequests, errorBody{Error: errorDetail{
			Code:          codeAccountLocked,
			Message:       locked.Error(),
			RetryAfter:    seconds,
			SessionClosed: locked.SessionClosed,
		}})
	case errors.As(err, &limit):
		seconds := int(limit.Until.Sub(server.clock()).Round(time.Second) / time.Second)
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeJSON(w, http.StatusTooManyRequests, errorBody{Error: errorDetail{
			Code:       codeDailyLimit,
			Message:    limit.Message,
			RetryAfter: seconds,
		}})
	case errors.Is(err, auth.ErrTooManyAttempts):
		w.Header().Set("Retry-After", strconv.Itoa(int(auth.AttemptWindow/time.Second)))
		writeError(w, http.StatusTooManyRequests, codeTooManyAttempts, err.Error())
	case errors.Is(err, auth.ErrBusy):
		w.Header().Set("Retry-After", strconv.Itoa(busyRetrySeconds))
		writeError(w, http.StatusServiceUnavailable, codeUnavailable, err.Error())
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, codeInvalidCredential, err.Error())
	case errors.Is(err, auth.ErrNotAuthenticated):
		writeError(w, http.StatusUnauthorized, codeNotAuthenticated, err.Error())
	case errors.Is(err, auth.ErrAccountDisabled):
		writeError(w, http.StatusForbidden, codeAccountDisabled, err.Error())
	case errors.Is(err, auth.ErrClientSuspended):
		writeError(w, http.StatusForbidden, codeClientSuspended, err.Error())
	case errors.Is(err, auth.ErrInvalidCode):
		writeFieldError(w, codeInvalidCode, "code", err.Error())
	case errors.Is(err, auth.ErrInvalidToken):
		writeError(w, http.StatusBadRequest, codeInvalidLink, err.Error())
	case errors.Is(err, auth.ErrWrongPassword):
		writeFieldError(w, codeWrongPassword, orDefault(fields.current, "password"), err.Error())
	case errors.As(err, &policy):
		writeFieldError(w, codeValidation, orDefault(fields.policy, "password"), policy.Message)
	case errors.Is(err, auth.ErrTwoFactorNotEnabled), errors.Is(err, auth.ErrTwoFactorNotStarted):
		writeError(w, http.StatusConflict, codeTwoFactorState, err.Error())
	case errors.Is(err, auth.ErrTwoFactorMandatory):
		writeError(w, http.StatusForbidden, codeTwoFactorRequired, err.Error())
	case errors.Is(err, platform.ErrTwoFactorSetupRequired):
		// La guardia de las rutas ya lo responde antes; esto es el respaldo de los servicios.
		writeError(w, http.StatusForbidden, codeTwoFactorSetup, err.Error())
	case errors.Is(err, platform.ErrNotClientOwner), errors.Is(err, spaces.ErrForbidden), errors.Is(err, spaces.ErrOwnerRoleReserved):
		writeError(w, http.StatusForbidden, codeForbidden, err.Error())
	case errors.Is(err, spaces.ErrArchived):
		writeError(w, http.StatusConflict, codeSpaceArchived, err.Error())
	case errors.Is(err, auth.ErrNotFound), errors.Is(err, platform.ErrNotFound):
		writeError(w, http.StatusNotFound, codeNotFound, "No se encontró el elemento.")
	case errors.As(err, &validation):
		writeFieldErrors(w, validation.Fields)
	case errors.As(err, &conflict):
		writeError(w, http.StatusConflict, codeConflict, conflict.Message)
	case errors.Is(err, platform.ErrSelf):
		writeError(w, http.StatusConflict, codeOwnAccount, err.Error())
	case errors.Is(err, platform.ErrInvalidCursor), errors.Is(err, audit.ErrInvalidCursor):
		writeError(w, http.StatusBadRequest, codeInvalidCursor, "El cursor de paginación no es válido.")
	case errors.Is(err, context.Canceled):
		// El navegador cerró la conexión: no hay a quién responderle.
	default:
		server.writeInternalError(w, r, err)
	}
}

// writeInternalError registra una falla interna y responde 500 con un mensaje genérico. El
// detalle del error nunca sale al usuario: puede traer datos de la base.
func (server *Server) writeInternalError(w http.ResponseWriter, r *http.Request, err error) {
	requestID := requestIDFrom(r.Context())
	server.logger.Error("error interno al atender una petición",
		"request_id", requestID,
		"method", r.Method,
		"path", r.URL.Path,
		"error", err,
	)
	writeJSON(w, http.StatusInternalServerError, errorBody{Error: errorDetail{
		Code:      codeInternal,
		Message:   "Ocurrió un error inesperado. Inténtalo de nuevo.",
		RequestID: requestID,
	}})
}

// orDefault devuelve el texto, o el valor por omisión si está vacío.
func orDefault(text string, fallback string) string {
	if text == "" {
		return fallback
	}
	return text
}

// fieldCheck junta los problemas de los campos de un formulario antes de llamar al servicio.
type fieldCheck struct {
	fields map[string]string
}

// add anota el problema de un campo. Si el campo ya tenía uno, se queda el primero.
func (check *fieldCheck) add(field string, message string) {
	if check.fields == nil {
		check.fields = map[string]string{}
	}
	if _, repeated := check.fields[field]; !repeated {
		check.fields[field] = message
	}
}

// text exige que un campo de texto traiga algo más que espacios.
func (check *fieldCheck) text(field string, value string) {
	if strings.TrimSpace(value) == "" {
		check.add(field, "Este dato es obligatorio.")
	}
}

// secret exige que venga una contraseña, un código o un token. No recorta espacios: en una
// contraseña cuentan.
func (check *fieldCheck) secret(field string, value string) {
	if value == "" {
		check.add(field, "Este dato es obligatorio.")
	}
}

// oneOf exige que un valor sea uno de los permitidos.
func (check *fieldCheck) oneOf(field string, value string, allowed ...string) {
	for _, candidate := range allowed {
		if value == candidate {
			return
		}
	}
	check.add(field, "El valor no es válido.")
}

// ok dice si no hubo problemas. Si los hubo, escribe el error de validación.
func (check *fieldCheck) ok(w http.ResponseWriter) bool {
	if len(check.fields) == 0 {
		return true
	}
	writeFieldErrors(w, check.fields)
	return false
}

// maxSearchLength es el largo máximo del texto de búsqueda de una lista.
const maxSearchLength = 100

// querySearch lee el parámetro q de una lista: el texto de búsqueda, recortado.
func querySearch(r *http.Request) string {
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	if runes := []rune(search); len(runes) > maxSearchLength {
		search = string(runes[:maxSearchLength])
	}
	return search
}

// queryLimit lee el parámetro limit de una lista y anota el problema si no es un entero
// positivo. Vacío devuelve cero: el tamaño de página por omisión.
func queryLimit(r *http.Request, check *fieldCheck) int {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return 0
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > 1000 {
		check.add("limit", "El tamaño de página no es válido.")
		return 0
	}
	return limit
}

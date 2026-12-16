package httpapi

import (
	"net/http"

	"github.com/eliver-perez/konto/internal/spaces"
)

// handleListNotificationPrefs devuelve la configuración de avisos del usuario de la sesión en
// cada uno de sus espacios («Mis avisos» en Mi cuenta).
func (server *Server) handleListNotificationPrefs(w http.ResponseWriter, r *http.Request, session sessionState) {
	prefs, err := server.spaces.NotificationPrefs(r.Context(), server.caller(r, session))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": prefs})
}

// handleSetNotificationPref activa o desactiva un aviso en un espacio y fija sus días de
// anticipación. Recibe {"enabled": true, "days_before": [5, 1]}.
func (server *Server) handleSetNotificationPref(w http.ResponseWriter, r *http.Request, session sessionState) {
	var body struct {
		Enabled    bool  `json:"enabled"`
		DaysBefore []int `json:"days_before"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	pref, err := server.spaces.SetNotificationPref(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("kind"), spaces.NotificationPrefInput{
		Enabled:    body.Enabled,
		DaysBefore: body.DaysBefore,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, pref)
}

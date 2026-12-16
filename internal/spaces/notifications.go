package spaces

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/platform"
)

// Tipos de aviso que cada usuario configura por espacio (sección 13.2). Los de seguridad no
// están aquí: no se pueden desactivar.
const (
	// NoticePaymentDue es el aviso de límite de pago de tarjeta, para Titulares y Editores.
	NoticePaymentDue = "payment_due"
)

// Límites de los días de anticipación de un aviso.
const (
	MinNoticeDays = 1
	MaxNoticeDays = 15
	// MaxNoticeThresholds es cuántos avisos (días distintos) se pueden pedir por tipo.
	MaxNoticeThresholds = 3
)

// DefaultPaymentDueDays son los días antes del límite de pago en que se avisa si el usuario no
// configuró otros (sección 13.2: 5 días y 1 día antes).
var DefaultPaymentDueDays = []int{5, 1}

// NotificationPref es la configuración de un aviso de un usuario en un espacio.
type NotificationPref struct {
	SpaceID   string `json:"space_id"`
	SpaceName string `json:"space_name"`
	Role      Role   `json:"role"`
	Kind      string `json:"kind"`
	// Available dice si el aviso aplica al usuario con su rol en el espacio (el de límite de
	// pago es para Titulares y Editores). Si no aplica, no se puede cambiar.
	Available bool `json:"available"`
	Enabled   bool `json:"enabled"`
	// DaysBefore son los días de anticipación, de mayor a menor.
	DaysBefore []int `json:"days_before"`
}

// NotificationPrefInput son los datos con los que se cambia un aviso.
type NotificationPrefInput struct {
	Enabled    bool
	DaysBefore []int
}

// noticeAvailable dice si un tipo de aviso aplica a un rol.
func noticeAvailable(kind string, role Role) bool {
	switch kind {
	case NoticePaymentDue:
		return role.Can(ActionCapture)
	default:
		return false
	}
}

// PaymentDuePreference lee, dentro de una transacción con el alcance del usuario, si el aviso
// de límite de pago está activo para él en un espacio y con qué días de anticipación. Sin
// configuración guardada, está activo con DefaultPaymentDueDays.
func PaymentDuePreference(ctx context.Context, tx pgx.Tx, spaceID string, userID string) (bool, []int, error) {
	const query = `
		SELECT
			enabled,
			days_before
		FROM notification_prefs
		WHERE user_id = $1
		  AND space_id = $2
		  AND kind = $3`
	var (
		enabled bool
		days    []int16
	)
	err := tx.QueryRow(ctx, query, userID, spaceID, NoticePaymentDue).Scan(&enabled, &days)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, slices.Clone(DefaultPaymentDueDays), nil
	}
	if err != nil {
		return false, nil, fmt.Errorf("espacios: no se pudo leer la configuración de avisos: %w", err)
	}
	return enabled, sortedDays(days), nil
}

// sortedDays convierte los días guardados en enteros, de mayor a menor.
func sortedDays(stored []int16) []int {
	days := make([]int, 0, len(stored))
	for _, day := range stored {
		days = append(days, int(day))
	}
	slices.Sort(days)
	slices.Reverse(days)
	return days
}

// NotificationPrefs devuelve la configuración de avisos del usuario de la sesión en cada uno de
// sus espacios en uso, por nombre de espacio («Mis avisos» en Mi cuenta).
func (service *Service) NotificationPrefs(ctx context.Context, caller platform.Caller) ([]NotificationPref, error) {
	prefs := []NotificationPref{}
	err := service.inApplication(ctx, caller, func(tx pgx.Tx) error {
		prefs = []NotificationPref{}
		const query = `
			SELECT` + spaceColumns + `,
				p.enabled,
				p.days_before
			FROM spaces s
			LEFT JOIN notification_prefs p
				ON p.space_id = s.id
				AND p.user_id = konto_user_id()
				AND p.kind = $1
			WHERE s.archived_at IS NULL
			ORDER BY
				lower(s.name),
				s.id`
		rows, err := tx.Query(ctx, query, NoticePaymentDue)
		if err != nil {
			return fmt.Errorf("espacios: no se pudo leer la configuración de avisos: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var (
				space   Space
				enabled *bool
				days    []int16
			)
			err := rows.Scan(
				&space.ID,
				&space.Name,
				&space.Timezone,
				&space.BaseCurrency,
				&space.Role,
				&space.ArchivedAt,
				&enabled,
				&days,
			)
			if err != nil {
				return fmt.Errorf("espacios: no se pudo leer la configuración de avisos: %w", err)
			}
			if !space.Role.Valid() {
				continue
			}
			prefs = append(prefs, buildPref(space, NoticePaymentDue, enabled, days))
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return prefs, nil
}

// buildPref arma la configuración de un aviso con lo guardado (nil si no hay nada guardado).
func buildPref(space Space, kind string, enabled *bool, days []int16) NotificationPref {
	pref := NotificationPref{
		SpaceID:    space.ID,
		SpaceName:  space.Name,
		Role:       space.Role,
		Kind:       kind,
		Available:  noticeAvailable(kind, space.Role),
		Enabled:    true,
		DaysBefore: slices.Clone(DefaultPaymentDueDays),
	}
	if enabled != nil {
		pref.Enabled = *enabled
		pref.DaysBefore = sortedDays(days)
	}
	return pref
}

// SetNotificationPref cambia un aviso del usuario de la sesión en un espacio: activo o no y los
// días de anticipación (de uno a tres valores distintos, de 1 a 15). Solo se cambia un aviso que
// aplica al rol del usuario. Es una preferencia personal: no va a la bitácora del espacio.
func (service *Service) SetNotificationPref(ctx context.Context, caller platform.Caller, spaceID string, kind string, input NotificationPrefInput) (NotificationPref, error) {
	var saved NotificationPref
	err := service.InSpace(ctx, caller, spaceID, Need{Action: ActionView}, func(tx pgx.Tx, access Access) error {
		if kind != NoticePaymentDue {
			return platform.ErrNotFound
		}
		if !noticeAvailable(kind, access.Space.Role) {
			return ErrForbidden
		}
		days, problem := cleanNoticeDays(input.DaysBefore)
		if problem != "" {
			return &platform.ValidationError{Fields: map[string]string{"days_before": problem}}
		}
		const upsert = `
			INSERT INTO notification_prefs (
				user_id,
				space_id,
				client_id,
				kind,
				enabled,
				days_before
			)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (user_id, space_id, kind) DO UPDATE
			SET
				enabled = excluded.enabled,
				days_before = excluded.days_before`
		_, err := tx.Exec(ctx, upsert,
			access.Caller.Identity.UserID,
			access.Space.ID,
			access.Caller.Identity.ClientID,
			kind,
			input.Enabled,
			days,
		)
		if err != nil {
			return fmt.Errorf("espacios: no se pudo guardar la configuración de avisos: %w", err)
		}
		enabled := input.Enabled
		stored := make([]int16, len(days))
		for index, day := range days {
			stored[index] = int16(day)
		}
		saved = buildPref(access.Space, kind, &enabled, stored)
		return nil
	})
	return saved, err
}

// cleanNoticeDays valida los días de anticipación y los deja sin repetir, de mayor a menor.
// Devuelve el problema, para el usuario, si no son válidos.
func cleanNoticeDays(days []int) ([]int, string) {
	if len(days) == 0 {
		return nil, "Elige al menos un día de anticipación."
	}
	cleaned := []int{}
	for _, day := range days {
		if day < MinNoticeDays || day > MaxNoticeDays {
			return nil, fmt.Sprintf("Los días de anticipación van de %d a %d.", MinNoticeDays, MaxNoticeDays)
		}
		if !slices.Contains(cleaned, day) {
			cleaned = append(cleaned, day)
		}
	}
	if len(cleaned) > MaxNoticeThresholds {
		return nil, fmt.Sprintf("Elige a lo más %d días de anticipación.", MaxNoticeThresholds)
	}
	slices.Sort(cleaned)
	slices.Reverse(cleaned)
	return cleaned, ""
}

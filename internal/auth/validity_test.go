package auth

import (
	"testing"

	"github.com/eliver-perez/konto/internal/notify"
)

// TestMailValidityMatchesLinks comprueba que un correo con enlace sigue vigente en la cola lo
// mismo que dura su enlace (D-048): si cambia uno, tiene que cambiar el otro.
func TestMailValidityMatchesLinks(t *testing.T) {
	if notify.Validity(notify.KindInvitation) != InvitationLifetime {
		t.Errorf("la invitación vale %v en la cola y su enlace %v", notify.Validity(notify.KindInvitation), InvitationLifetime)
	}
	if notify.Validity(notify.KindPasswordReset) != PasswordResetLifetime {
		t.Errorf("el restablecimiento vale %v en la cola y su enlace %v", notify.Validity(notify.KindPasswordReset), PasswordResetLifetime)
	}
}

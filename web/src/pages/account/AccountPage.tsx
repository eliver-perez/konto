import { useState } from "react";

import { PageHeader } from "../../components/PageHeader";
import { AppearanceSection } from "./AppearanceSection";
import { NotificationsSection } from "./NotificationsSection";
import { PasswordSection } from "./PasswordSection";
import { ProfileSection } from "./ProfileSection";
import { SessionsSection } from "./SessionsSection";
import { TrustedDevicesSection } from "./TrustedDevicesSection";
import { TwoFactorSection } from "./TwoFactorSection";

/**
 * Mi cuenta (sección 15.3): datos, contraseña, verificación en dos pasos, sesiones
 * abiertas, dispositivos recordados, avisos por correo y apariencia. Cada sección carga sus
 * propios datos.
 */
export function AccountPage() {
  // Al activar o desactivar la verificación en dos pasos, el servidor olvida los
  // dispositivos recordados. Esa sección se vuelve a montar para leerlos de nuevo.
  const [securityVersion, setSecurityVersion] = useState(0);

  return (
    <div className="page">
      <PageHeader
        title="Mi cuenta"
        lead="Tus datos de acceso, la seguridad de tu cuenta y tus avisos."
      />
      <ProfileSection />
      <PasswordSection />
      <TwoFactorSection onChanged={() => setSecurityVersion((current) => current + 1)} />
      <SessionsSection />
      <TrustedDevicesSection key={securityVersion} />
      <NotificationsSection />
      <AppearanceSection />
    </div>
  );
}

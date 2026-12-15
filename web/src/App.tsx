import { Navigate, Route, Routes } from "react-router";

import { AppShell } from "./components/AppShell";
import { AccountPage } from "./pages/account/AccountPage";
import { AdminLayout } from "./pages/admin/AdminLayout";
import { AuditPage } from "./pages/admin/AuditPage";
import { ClientDetailPage } from "./pages/admin/ClientDetailPage";
import { ClientsPage } from "./pages/admin/ClientsPage";
import { UsersPage } from "./pages/admin/UsersPage";
import { ClientSettingsPage } from "./pages/client/ClientSettingsPage";
import { ComingSoonPage } from "./pages/ComingSoonPage";
import { ForgotPasswordPage } from "./pages/ForgotPasswordPage";
import { HomePage } from "./pages/HomePage";
import { InvitationPage } from "./pages/InvitationPage";
import { LoginPage } from "./pages/LoginPage";
import { MorePage } from "./pages/MorePage";
import { NotFoundPage } from "./pages/NotFoundPage";
import { ResetPasswordPage } from "./pages/ResetPasswordPage";
import { MembersPage } from "./pages/space/MembersPage";
import { PeoplePage } from "./pages/space/PeoplePage";
import { SpaceAuditPage } from "./pages/space/SpaceAuditPage";
import { SpaceGeneralPage } from "./pages/space/SpaceGeneralPage";
import { SpaceSettingsLayout } from "./pages/space/SpaceSettingsLayout";
import { TwoFactorPage } from "./pages/TwoFactorPage";
import { AdminOnly } from "./routes/AdminOnly";
import { ClientOwnerOnly } from "./routes/ClientOwnerOnly";
import { GuestOnly } from "./routes/GuestOnly";
import { PendingOnly } from "./routes/PendingOnly";
import { SignedIn } from "./routes/SignedIn";
import { SpaceOwnerOnly } from "./routes/SpaceOwnerOnly";

/**
 * Rutas de la aplicación. Las guardias (src/routes) deciden quién ve cada grupo según el
 * estado de la sesión:
 *
 *  - Los enlaces de correo (/invitacion y /restablecer) se abren con o sin sesión.
 *  - GuestOnly: pantallas para quien no ha entrado.
 *  - PendingOnly: el código de dos pasos, entre la contraseña y la sesión completa.
 *  - SignedIn: la aplicación. Dentro, SpaceOwnerOnly reserva la configuración y la bitácora
 *    del espacio abierto a su Titular; ClientOwnerOnly, la configuración del cliente a su
 *    titular; y AdminOnly, el panel a los superadministradores.
 *
 * Las direcciones están en español porque son las que ve el usuario. Las de /invitacion y
 * /restablecer deben coincidir con los enlaces que arma el servidor (internal/auth).
 */
export function App() {
  return (
    <Routes>
      <Route
        path="/invitacion"
        element={<InvitationPage />}
      />
      <Route
        path="/restablecer"
        element={<ResetPasswordPage />}
      />
      <Route element={<GuestOnly />}>
        <Route
          path="/entrar"
          element={<LoginPage />}
        />
        <Route
          path="/recuperar"
          element={<ForgotPasswordPage />}
        />
      </Route>
      <Route element={<PendingOnly />}>
        <Route
          path="/entrar/verificacion"
          element={<TwoFactorPage />}
        />
      </Route>
      <Route element={<SignedIn />}>
        <Route element={<AppShell />}>
          <Route
            index
            element={<HomePage />}
          />
          <Route
            path="/movimientos"
            element={
              <ComingSoonPage
                title="Movimientos"
                description="Aquí verás tus gastos e ingresos, con filtros y búsqueda."
              />
            }
          />
          <Route
            path="/capturar"
            element={
              <ComingSoonPage
                title="Capturar"
                description="Aquí podrás registrar un gasto o un ingreso en segundos."
              />
            }
          />
          <Route
            path="/tarjetas"
            element={
              <ComingSoonPage
                title="Tarjetas"
                description="Aquí verás tus tarjetas con su periodo actual, pagos y meses sin intereses."
              />
            }
          />
          <Route
            path="/mas"
            element={<MorePage />}
          />
          <Route
            path="/cuenta"
            element={<AccountPage />}
          />
          <Route element={<SpaceOwnerOnly />}>
            <Route
              path="/espacio"
              element={<SpaceSettingsLayout />}
            >
              <Route
                index
                element={
                  <Navigate
                    to="/espacio/miembros"
                    replace
                  />
                }
              />
              <Route
                path="miembros"
                element={<MembersPage />}
              />
              <Route
                path="personas"
                element={<PeoplePage />}
              />
              <Route
                path="general"
                element={<SpaceGeneralPage />}
              />
            </Route>
            <Route
              path="/bitacora"
              element={<SpaceAuditPage />}
            />
          </Route>
          <Route element={<ClientOwnerOnly />}>
            <Route
              path="/cliente"
              element={<ClientSettingsPage />}
            />
          </Route>
          <Route
            path="/admin"
            element={<AdminOnly />}
          >
            <Route element={<AdminLayout />}>
              <Route
                index
                element={
                  <Navigate
                    to="/admin/clientes"
                    replace
                  />
                }
              />
              <Route
                path="clientes"
                element={<ClientsPage />}
              />
              <Route
                path="clientes/:id"
                element={<ClientDetailPage />}
              />
              <Route
                path="usuarios"
                element={<UsersPage />}
              />
              <Route
                path="bitacora"
                element={<AuditPage />}
              />
            </Route>
          </Route>
          <Route
            path="*"
            element={<NotFoundPage />}
          />
        </Route>
      </Route>
    </Routes>
  );
}

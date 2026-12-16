import { Navigate, Route, Routes } from "react-router";

import { AppShell } from "./components/AppShell";
import { AccountPage } from "./pages/account/AccountPage";
import { AccountDetailPage } from "./pages/accounts/AccountDetailPage";
import { AccountsPage } from "./pages/accounts/AccountsPage";
import { CardDetailPage } from "./pages/cards/CardDetailPage";
import { CardsPage } from "./pages/cards/CardsPage";
import { AdminLayout } from "./pages/admin/AdminLayout";
import { AuditPage } from "./pages/admin/AuditPage";
import { CatalogPage } from "./pages/admin/CatalogPage";
import { ClientDetailPage } from "./pages/admin/ClientDetailPage";
import { ClientsPage } from "./pages/admin/ClientsPage";
import { OutboxPage } from "./pages/admin/OutboxPage";
import { SystemPage } from "./pages/admin/SystemPage";
import { UsersPage } from "./pages/admin/UsersPage";
import { QuickCapturePage } from "./pages/capture/QuickCapturePage";
import { ClientSettingsPage } from "./pages/client/ClientSettingsPage";
import { ForgotPasswordPage } from "./pages/ForgotPasswordPage";
import { HomePage } from "./pages/HomePage";
import { IncomePage } from "./pages/income/IncomePage";
import { InvitationPage } from "./pages/InvitationPage";
import { LoginPage } from "./pages/LoginPage";
import { MorePage } from "./pages/MorePage";
import { MovementDetailPage } from "./pages/movements/MovementDetailPage";
import { MovementsPage } from "./pages/movements/MovementsPage";
import { NotFoundPage } from "./pages/NotFoundPage";
import { ResetPasswordPage } from "./pages/ResetPasswordPage";
import { CategoriesPage } from "./pages/space/CategoriesPage";
import { ExchangeRatesPage } from "./pages/space/ExchangeRatesPage";
import { MembersPage } from "./pages/space/MembersPage";
import { PeoplePage } from "./pages/space/PeoplePage";
import { RulesPage } from "./pages/space/RulesPage";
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
import { SpaceRequired } from "./routes/SpaceRequired";

/**
 * Rutas de la aplicación. Las guardias (src/routes) deciden quién ve cada grupo según el
 * estado de la sesión:
 *
 *  - Los enlaces de correo (/invitacion y /restablecer) se abren con o sin sesión.
 *  - GuestOnly: pantallas para quien no ha entrado.
 *  - PendingOnly: el código de dos pasos, entre la contraseña y la sesión completa.
 *  - SignedIn: la aplicación. Dentro, SpaceRequired pide un espacio abierto para las pantallas
 *    de finanzas; SpaceOwnerOnly reserva la configuración y la bitácora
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
          <Route element={<SpaceRequired />}>
            <Route
              path="/tarjetas"
              element={<CardsPage />}
            />
            <Route
              path="/tarjetas/:id"
              element={<CardDetailPage />}
            />
            <Route
              path="/cuentas"
              element={<AccountsPage />}
            />
            <Route
              path="/cuentas/:id"
              element={<AccountDetailPage />}
            />
            <Route
              path="/movimientos"
              element={<MovementsPage />}
            />
            <Route
              path="/movimientos/:id"
              element={<MovementDetailPage />}
            />
            <Route
              path="/capturar"
              element={<QuickCapturePage />}
            />
            <Route
              path="/ingresos"
              element={<IncomePage />}
            />
          </Route>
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
                path="categorias"
                element={<CategoriesPage />}
              />
              <Route
                path="reglas"
                element={<RulesPage />}
              />
              <Route
                path="tipos-de-cambio"
                element={<ExchangeRatesPage />}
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
                path="catalogo"
                element={<CatalogPage />}
              />
              <Route
                path="correo"
                element={<OutboxPage />}
              />
              <Route
                path="sistema"
                element={<SystemPage />}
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

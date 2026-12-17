import { Suspense } from "react";
import { Navigate, Route, Routes } from "react-router";

import { AppShell } from "./components/AppShell";
import { SplashScreen } from "./components/SplashScreen";
import {
  AccountDetailPage,
  AccountPage,
  AccountsPage,
  AdminLayout,
  AuditPage,
  BudgetsPage,
  CardDetailPage,
  CardsPage,
  CatalogPage,
  CategoriesPage,
  CfdiDetailPage,
  CfdiPage,
  ClientDetailPage,
  ClientSettingsPage,
  ClientsPage,
  ExchangeRatesPage,
  FixedExpensesPage,
  HomePage,
  ImportPreviewPage,
  ImportsPage,
  IncomePage,
  LeaksPage,
  MembersPage,
  MovementDetailPage,
  MovementsPage,
  OutboxPage,
  PeoplePage,
  ProfilePage,
  ProfilesPage,
  QuickCapturePage,
  RulesPage,
  SpaceAuditPage,
  SpaceGeneralPage,
  SpaceSettingsLayout,
  SystemPage,
  TaxIdsPage,
  ToIdentifyPage,
  UsersPage,
} from "./lazyPages";
import { ForgotPasswordPage } from "./pages/ForgotPasswordPage";
import { InvitationPage } from "./pages/InvitationPage";
import { LoginPage } from "./pages/LoginPage";
import { MorePage } from "./pages/MorePage";
import { NotFoundPage } from "./pages/NotFoundPage";
import { ResetPasswordPage } from "./pages/ResetPasswordPage";
import { TwoFactorPage } from "./pages/TwoFactorPage";
import { AdminOnly } from "./routes/AdminOnly";
import { ClientRequired } from "./routes/ClientRequired";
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
 *  - SignedIn: la aplicación. Dentro, ClientRequired manda al panel al superadministrador sin
 *    cliente, que no tiene Inicio, finanzas ni configuración; SpaceRequired pide un espacio
 *    abierto para las pantallas de finanzas; SpaceOwnerOnly reserva la configuración y la
 *    bitácora del espacio abierto a su Titular; ClientOwnerOnly, la configuración del cliente a
 *    su titular; y AdminOnly, el panel a los superadministradores. Mi cuenta y «Más» quedan
 *    para todos.
 *
 * Las direcciones están en español porque son las que ve el usuario. Las de /invitacion y
 * /restablecer deben coincidir con los enlaces que arma el servidor (internal/auth).
 *
 * Las pantallas del acceso van en el paquete inicial; las de la app se descargan por sección
 * (src/lazyPages.ts, D-075) y se dibujan dentro del LazySection de AppShell, que muestra la carga
 * y los errores de descarga. El Suspense de aquí solo es la red de seguridad para una pantalla
 * perezosa que quedara fuera de AppShell.
 */
export function App() {
  return (
    <Suspense fallback={<SplashScreen />}>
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
            <Route element={<ClientRequired />}>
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
                <Route
                  path="/gastos-fijos"
                  element={<FixedExpensesPage />}
                />
                <Route
                  path="/fugas"
                  element={<LeaksPage />}
                />
                <Route
                  path="/topes"
                  element={<BudgetsPage />}
                />
                <Route
                  path="/importaciones"
                  element={<ImportsPage />}
                />
                <Route
                  path="/importaciones/:id"
                  element={<ImportPreviewPage />}
                />
                <Route
                  path="/por-identificar"
                  element={<ToIdentifyPage />}
                />
                <Route
                  path="/cfdi"
                  element={<CfdiPage />}
                />
                <Route
                  path="/cfdi/:id"
                  element={<CfdiDetailPage />}
                />
              </Route>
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
                    path="rfc"
                    element={<TaxIdsPage />}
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
            </Route>
            <Route
              path="/mas"
              element={<MorePage />}
            />
            <Route
              path="/cuenta"
              element={<AccountPage />}
            />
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
                  path="perfiles"
                  element={<ProfilesPage />}
                />
                <Route
                  path="perfiles/:id"
                  element={<ProfilePage />}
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
    </Suspense>
  );
}

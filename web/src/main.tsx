import { StrictMode, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter, Link, Navigate, Route, Routes } from "react-router-dom";
import "@fontsource/ibm-plex-sans/400.css";
import "@fontsource/ibm-plex-sans/500.css";
import "@fontsource/ibm-plex-sans/600.css";
import "@fontsource/ibm-plex-sans/700.css";
import "@fontsource/ibm-plex-mono/400.css";
import "@fontsource/ibm-plex-mono/500.css";
import "@fontsource/ibm-plex-mono/600.css";
import "./styles/tokens.css";
import "./styles/base.css";
import "./styles/controls.css";
import "./styles/panels.css";
import "./styles/shell.css";
import "./styles/map.css";
import "./styles/dashboard.css";
import "./styles/devices.css";
import "./styles/faceplate.css";
import "./styles/pollers.css";
import "./styles/noc.css";
import "./styles/login.css";
import "./styles/report.css";
import "./styles/forecast.css";
import "./styles/print.css";
import { applyTheme } from "./theme";
import { I18nProvider, useI18n } from "./i18n";
import { SessionProvider, useSession } from "./session";
import { api, qs, type Alert } from "./api";
import { useLive } from "./live";
import { Empty, ToastProvider, Loading } from "./components/ui";
import { Layout } from "./components/Layout";
import { Login } from "./pages/Login";
import { Dashboard } from "./pages/Dashboard";
import { Devices } from "./pages/Devices";
import { DeviceDetail } from "./pages/DeviceDetail";
import { AddDevice } from "./pages/AddDevice";
import { Alerts } from "./pages/Alerts";
import { Clients } from "./pages/Clients";
import { Rules } from "./pages/Rules";
import { Channels } from "./pages/Channels";
import { Credentials } from "./pages/Credentials";
import { Tenants } from "./pages/Tenants";
import { Users } from "./pages/Users";
import { Profile } from "./pages/Profile";
import { Pollers } from "./pages/Pollers";
import { NetworkMapPage } from "./pages/NetworkMap";
import { Noc } from "./pages/Noc";
import { Reports } from "./pages/Reports";

applyTheme();

/** Alerts nobody has acknowledged yet, for the rail badge and the bell. */
function useUnackedAlerts(): number {
  const { me, scope } = useSession();
  const [n, setN] = useState(0);
  const key = JSON.stringify(scope);
  const load = () => {
    if (!me) return;
    api
      .get<Alert[]>(`/alerts${qs({ ...scope, state: "firing", limit: 1000 })}`)
      .then((a) => setN(a.length))
      .catch(() => {});
  };
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(load, [me, key]);
  useLive(["alert"], load, 1500);
  return n;
}

function App() {
  const { me, loading } = useSession();
  const { t } = useI18n();
  const openAlerts = useUnackedAlerts();
  useEffect(() => {
    document.documentElement.lang = me?.user.locale === "en" ? "en" : "id";
  }, [me]);
  if (loading) return <Loading />;
  if (!me) return <Login />;
  const role = me.user.role;
  return (
    <Routes>
      <Route path="noc" element={<Noc />} />
      <Route element={<Layout openAlerts={openAlerts} />}>
        <Route index element={<Dashboard />} />
        <Route path="devices" element={<Devices />} />
        <Route path="devices/new" element={me.can_edit ? <AddDevice /> : <Navigate to="/devices" replace />} />
        <Route path="devices/:id" element={<DeviceDetail />} />
        <Route path="map" element={<NetworkMapPage />} />
        <Route path="alerts" element={<Alerts />} />
        <Route path="clients" element={<Clients />} />
        <Route path="reports" element={<Reports />} />
        <Route path="rules" element={<Rules />} />
        <Route path="channels" element={<Channels />} />
        <Route path="credentials" element={<Credentials />} />
        <Route path="tenants" element={role === "platform_admin" || role === "noc" ? <Tenants /> : <Navigate to="/" replace />} />
        <Route path="pollers" element={role === "platform_admin" || role === "noc" ? <Pollers /> : <Navigate to="/" replace />} />
        <Route path="users" element={role === "platform_admin" || role === "tenant_admin" ? <Users /> : <Navigate to="/" replace />} />
        <Route path="profile" element={<Profile />} />
        <Route
          path="*"
          element={
            <Empty
              action={
                <Link to="/" className="btn btn-primary">
                  {t("app.backHome")}
                </Link>
              }
            >
              {t("app.notFound")}
            </Empty>
          }
        />
      </Route>
    </Routes>
  );
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <BrowserRouter>
      <I18nProvider>
        <ToastProvider>
          <SessionProvider>
            <App />
          </SessionProvider>
        </ToastProvider>
      </I18nProvider>
    </BrowserRouter>
  </StrictMode>,
);

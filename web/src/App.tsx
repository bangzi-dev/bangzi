import { ThemeProvider } from "next-themes";
import { useEffect, useState } from "react";
import { AppShell } from "./components/app-shell";
import { api, UNAUTHORIZED_EVENT } from "./lib/api";
import type { Session } from "./lib/types";
import { I18nProvider } from "./lib/use-i18n";
import { useRoute } from "./lib/use-route";
import { ChannelsPage } from "./pages/channels";
import { LoginPage } from "./pages/login";
import { MaintenancePage } from "./pages/maintenance";
import { MonitorDetailPage } from "./pages/monitor-detail";
import { MonitorsPage } from "./pages/monitors";
import { OverviewPage } from "./pages/overview";
import { PluginsPage } from "./pages/plugins";
import { SettingsPage } from "./pages/settings";
import { StatusPageEditorPage } from "./pages/status-page-editor";
import { StatusPagesPage } from "./pages/status-pages";
import { LoadingBlock } from "./components/states";
import { Toaster } from "./components/ui/sonner";

function Routes({ session, onSession }: { session: Session; onSession: () => void }) {
  const route = useRoute();

  if (session.setupRequired || !session.authenticated) {
    return <LoginPage setupRequired={session.setupRequired} onAuthenticated={onSession} />;
  }

  const logout = () => {
    void api.logout().finally(onSession);
  };

  return (
    <AppShell route={route} user={session.user} onLogout={logout}>
      {route.name === "overview" ? <OverviewPage /> : null}
      {route.name === "monitors" ? <MonitorsPage /> : null}
      {route.name === "monitor" ? <MonitorDetailPage id={route.id} /> : null}
      {route.name === "channels" ? <ChannelsPage /> : null}
      {route.name === "plugins" ? <PluginsPage /> : null}
      {route.name === "status-pages" ? <StatusPagesPage /> : null}
      {route.name === "maintenance" ? <MaintenancePage /> : null}
      {route.name === "status-page" ? <StatusPageEditorPage key={route.id} id={route.id} /> : null}
      {route.name === "settings" ? <SettingsPage /> : null}
    </AppShell>
  );
}

export function App() {
  const [session, setSession] = useState<Session | null>(null);

  const refresh = () => {
    void api
      .session()
      .then(setSession)
      .catch(() => setSession({ authenticated: false, setupRequired: false }));
  };

  useEffect(refresh, []);

  useEffect(() => {
    window.addEventListener(UNAUTHORIZED_EVENT, refresh);
    return () => window.removeEventListener(UNAUTHORIZED_EVENT, refresh);
  }, []);

  return (
    <ThemeProvider attribute="class" defaultTheme="system" enableSystem storageKey="bangzi.theme">
      <I18nProvider>
        {session === null ? (
          <div className="mx-auto max-w-md p-10">
            <LoadingBlock rows={4} />
          </div>
        ) : (
          <Routes session={session} onSession={refresh} />
        )}
        <Toaster />
      </I18nProvider>
    </ThemeProvider>
  );
}

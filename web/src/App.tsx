import { ThemeProvider } from "next-themes";
import { QueryClientProvider } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";
import { AppShell } from "./components/app-shell";
import { api, UNAUTHORIZED_EVENT } from "./lib/api";
import { createQueryClient } from "./lib/query-client";
import { BUILD_REFRESH_EVENT, loadBuild } from "./lib/build-info";
import type { BuildInfo, Session } from "./lib/types";
import { I18nProvider } from "./lib/use-i18n";
import { useRoute } from "./lib/use-route";
import { routePath } from "./lib/router";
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

function Routes({ session, build, onSession }: { session: Session; build: BuildInfo | null; onSession: () => void }) {
  const route = useRoute();
  const path = routePath(route);
  // A new page starts at the top — after it has painted, not before, so the
  // page being left never visibly jumps when a tab is tapped mid-scroll.
  useEffect(() => {
    window.scrollTo(0, 0);
  }, [path]);

  if (session.setupRequired || !session.authenticated) {
    return <LoginPage setupRequired={session.setupRequired} build={build} onAuthenticated={onSession} />;
  }

  const logout = () => {
    void api.logout().finally(onSession);
  };

  return (
    <AppShell route={route} user={session.user} build={build} onLogout={logout}>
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
  const [queryClient] = useState(createQueryClient);
  const [session, setSession] = useState<Session | null>(null);
  // Fetched once and kept for the life of the page: it cannot change without a
  // restart, and the footer showing it is the point of the endpoint.
  const [build, setBuild] = useState<BuildInfo | null>(null);
  // Mirrored in a ref so refresh can ask "do we have one already" without
  // capturing stale state, and so two callers never race the same fetch.
  const buildState = useRef<{ value: BuildInfo | null; loading: boolean }>({ value: null, loading: false });

  const ensureBuild = useCallback(async () => {
    const state = buildState.current;
    if (state.value || state.loading) return;
    state.loading = true;
    const info = await loadBuild(() => api.version());
    state.loading = false;
    if (info) {
      state.value = info;
      setBuild(info);
    }
  }, []);

  // The update notice depends on a setting, so a saved setting can change the
  // answer without the binary changing. Drop the memo and ask again.
  const reloadBuild = useCallback(() => {
    buildState.current = { value: null, loading: false };
    void ensureBuild();
  }, [ensureBuild]);

  const refresh = useCallback(() => {
    void api
      .session()
      .then((fresh) => {
        if (!fresh.authenticated) queryClient.clear();
        setSession(fresh);
      })
      .catch(() => setSession({ authenticated: false, setupRequired: false }));
    // A version lost to a proxy that was restarting comes back with the next
    // session refresh, instead of leaving the tab without one until a reload.
    void ensureBuild();
  }, [ensureBuild, queryClient]);

  useEffect(refresh, [refresh]);

  useEffect(() => {
    window.addEventListener(UNAUTHORIZED_EVENT, refresh);
    window.addEventListener(BUILD_REFRESH_EVENT, reloadBuild);
    return () => {
      window.removeEventListener(UNAUTHORIZED_EVENT, refresh);
      window.removeEventListener(BUILD_REFRESH_EVENT, reloadBuild);
    };
  }, [refresh, reloadBuild]);

  return (
    <QueryClientProvider client={queryClient}>
      <ThemeProvider attribute="class" defaultTheme="system" enableSystem storageKey="bangzi.theme">
        <I18nProvider>
          {session === null ? (
            <div className="mx-auto max-w-md p-10">
              <LoadingBlock rows={4} />
            </div>
          ) : (
            <Routes session={session} build={build} onSession={refresh} />
          )}
          <Toaster />
        </I18nProvider>
      </ThemeProvider>
    </QueryClientProvider>
  );
}

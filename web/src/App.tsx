import { ThemeProvider } from "next-themes";
import { QueryClientProvider } from "@tanstack/react-query";
import {
  Component,
  lazy,
  Suspense,
  type ComponentType,
  type ReactNode,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import { AppShell } from "./components/app-shell";
import { api, UNAUTHORIZED_EVENT } from "./lib/api";
import { createQueryClient } from "./lib/query-client";
import { BUILD_REFRESH_EVENT, loadBuild } from "./lib/build-info";
import type { BuildInfo, Session } from "./lib/types";
import { I18nProvider } from "./lib/use-i18n";
import { useRoute } from "./lib/use-route";
import { routePath } from "./lib/router";
import { LoginPage } from "./pages/login";
import { OverviewPage } from "./pages/overview";
import { ErrorBlock, LoadingBlock } from "./components/states";
import { Toaster } from "./components/ui/sonner";

// Authenticated pages other than the overview (the default landing page)
// load on first navigation, so the login and overview screens do not pay
// for rarely visited pages or their page-only dependencies (recharts on
// the monitor detail page, dnd-kit in the status page editor).
//
// A chunk can 404 when the binary is updated while a tab stays open: the
// cached shell then asks for a chunk hash that no longer exists. Reload
// once to pick up the new index instead of stranding the user on an error.
const CHUNK_RELOAD_KEY = "bangzi.chunk-reload";
function clearChunkReload() {
  try {
    sessionStorage.removeItem(CHUNK_RELOAD_KEY);
  } catch {
    // Storage unavailable (private mode): nothing to clear.
  }
}
function lazyPage(load: () => Promise<{ default: ComponentType<any> }>) {
  return lazy(async (): Promise<{ default: ComponentType<any> }> => {
    try {
      const mod = await load();
      clearChunkReload();
      return mod;
    } catch (err) {
      try {
        if (!sessionStorage.getItem(CHUNK_RELOAD_KEY)) {
          sessionStorage.setItem(CHUNK_RELOAD_KEY, "1");
          window.location.reload();
          return new Promise<never>(() => {});
        }
      } catch {
        // Storage unavailable (private mode): fall through and surface the error.
      }
      throw err;
    }
  });
}

const ChannelsPage = lazyPage(() => import("./pages/channels").then((m) => ({ default: m.ChannelsPage })));
const MaintenancePage = lazyPage(() => import("./pages/maintenance").then((m) => ({ default: m.MaintenancePage })));
const MonitorDetailPage = lazyPage(() =>
  import("./pages/monitor-detail").then((m) => ({ default: m.MonitorDetailPage })),
);
const MonitorFormPage = lazyPage(() =>
  import("./pages/monitor-form-page").then((m) => ({ default: m.MonitorFormPage })),
);
const MonitorsPage = lazyPage(() => import("./pages/monitors").then((m) => ({ default: m.MonitorsPage })));
const PluginsPage = lazyPage(() => import("./pages/plugins").then((m) => ({ default: m.PluginsPage })));
const ProbesPage = lazyPage(() => import("./pages/probes").then((m) => ({ default: m.ProbesPage })));
const SettingsPage = lazyPage(() => import("./pages/settings").then((m) => ({ default: m.SettingsPage })));
const StatusPageEditorPage = lazyPage(() =>
  import("./pages/status-page-editor").then((m) => ({ default: m.StatusPageEditorPage })),
);
const StatusPagesPage = lazyPage(() => import("./pages/status-pages").then((m) => ({ default: m.StatusPagesPage })));

// Shows a retry affordance instead of a blank screen when a page chunk
// still fails after the one automatic reload. Keyed by route in Routes so
// navigating elsewhere resets it.
class LazyPageBoundary extends Component<
  { children: ReactNode; renderError: (error: unknown) => ReactNode },
  { error: unknown }
> {
  state: { error: unknown } = { error: null };
  static getDerivedStateFromError(error: unknown) {
    return { error };
  }
  render() {
    return this.state.error ? this.props.renderError(this.state.error) : this.props.children;
  }
}

function Routes({ session, build, onSession }: { session: Session; build: BuildInfo | null; onSession: () => void }) {
  const route = useRoute();
  const path = routePath(route);
  // A new page starts at the top — after it has painted, not before, so the
  // page being left never visibly jumps when a tab is tapped mid-scroll.
  useEffect(() => {
    window.scrollTo(0, 0);
  }, [path]);

  if (session.setupRequired || !session.authenticated) {
    return <LoginPage setupRequired={session.setupRequired} onAuthenticated={onSession} />;
  }

  const logout = () => {
    void api.logout().finally(onSession);
  };

  return (
    <AppShell route={route} user={session.user} build={build} onLogout={logout}>
      <LazyPageBoundary
        key={path}
        renderError={(error) => (
          <ErrorBlock
            error={error}
            onRetry={() => {
              clearChunkReload();
              window.location.reload();
            }}
          />
        )}
      >
        <Suspense fallback={<LoadingBlock rows={4} />}>
          {route.name === "overview" ? <OverviewPage /> : null}
          {route.name === "monitors" ? <MonitorsPage /> : null}
          {route.name === "monitor" ? <MonitorDetailPage id={route.id} /> : null}
          {route.name === "monitor-new" ? (
            <MonitorFormPage key="new" presetKind={route.kind} cloneId={route.cloneId} />
          ) : null}
          {route.name === "monitor-edit" ? <MonitorFormPage key={route.id} id={route.id} /> : null}
          {route.name === "channels" ? <ChannelsPage /> : null}
          {route.name === "plugins" ? <PluginsPage /> : null}
          {route.name === "probes" ? <ProbesPage /> : null}
          {route.name === "status-pages" ? <StatusPagesPage /> : null}
          {route.name === "maintenance" ? <MaintenancePage /> : null}
          {route.name === "status-page" ? <StatusPageEditorPage key={route.id} id={route.id} /> : null}
          {route.name === "settings" ? <SettingsPage /> : null}
        </Suspense>
      </LazyPageBoundary>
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

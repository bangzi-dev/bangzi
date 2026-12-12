import type {
  APIToken,
  APITokenCreated,
  AppAlternativeRef,
  AppCatalogCategory,
  AppListing,
  AppListingInput,
  BuildInfo,
  NotificationDelivery,
  Availability,
  Channel,
  ChannelInput,
  CheckOutcome,
  ChannelTestResult,
  CheckResult,
  Dashboard,
  Incident,
  InstallResult,
  Market,
  MarketAttempt,
  Maintenance,
  MaintenanceInput,
  Monitor,
  MonitorInput,
  PageAnnouncement,
  PageAnnouncementInput,
  PluginDetail,
  PluginInfo,
  Probe,
  ProbeCreated,
  ProbeDetail,
  ProbeSummary,
  ProbeTrend,
  ProbeUpdateInput,
  ProbeWindow,
  Session,
  Settings,
  StatusPage,
  StatusPageInput,
  TestAlertResult,
  UptimeBucket,
  User,
} from "./types";

const BASE = "/api/v1";

// The SPA listens for this so an expired session bounces the user to the login screen from any page.
export const UNAUTHORIZED_EVENT = "bangzi:unauthorized";

type ApiFailure = {
  message: string;
  code?: string;
  attempts?: MarketAttempt[];
};

export class ApiError extends Error {
  readonly status: number;
  // code and attempts are the classification the market routes add to the
  // error envelope; every other endpoint leaves them empty.
  readonly code?: string;
  readonly attempts?: MarketAttempt[];

  constructor(failure: ApiFailure, status: number) {
    super(failure.message);
    this.name = "ApiError";
    this.status = status;
    this.code = failure.code;
    this.attempts = failure.attempts;
  }
}

type Query = Record<string, string | number | boolean | undefined>;

function query(params?: Query): string {
  if (!params) return "";
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === "") continue;
    search.set(key, String(value));
  }
  const encoded = search.toString();
  return encoded ? `?${encoded}` : "";
}

function asAttempts(value: unknown): MarketAttempt[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const attempts = value.filter(
    (item): item is MarketAttempt =>
      Boolean(item) &&
      typeof item === "object" &&
      typeof (item as MarketAttempt).url === "string" &&
      typeof (item as MarketAttempt).reason === "string",
  );
  return attempts.length > 0 ? attempts : undefined;
}

async function readFailure(response: Response): Promise<ApiFailure> {
  const fallback: ApiFailure = { message: `HTTP ${response.status}` };
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    // A non-JSON error body (proxy, panic) still deserves a readable fallback.
    return fallback;
  }
  if (!body || typeof body !== "object") return fallback;

  const record = body as { error?: unknown; code?: unknown; attempts?: unknown };
  const message = typeof record.error === "string" && record.error.length > 0 ? record.error : fallback.message;
  const code = typeof record.code === "string" && record.code.length > 0 ? record.code : undefined;
  return { message, code, attempts: asAttempts(record.attempts) };
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (init.body !== undefined) headers.set("Content-Type", "application/json");
  const response = await fetch(`${BASE}/${path}`, { ...init, headers, credentials: "include" });
  if (response.status === 401) window.dispatchEvent(new CustomEvent(UNAUTHORIZED_EVENT));
  if (!response.ok) throw new ApiError(await readFailure(response), response.status);
  if (response.status === 204) return undefined as T;
  // Endpoints such as the manual check answer 202 with no body, so an empty
  // payload must not be handed to JSON.parse.
  const payload = await response.text();
  return (payload === "" ? undefined : JSON.parse(payload)) as T;
}

function json(body: unknown): RequestInit {
  return { body: JSON.stringify(body) };
}

// A multipart body must keep the boundary the browser generates, so this path
// deliberately skips the JSON Content-Type the shared request helper sets.
async function upload<T>(path: string, body: FormData): Promise<T> {
  const response = await fetch(`${BASE}/${path}`, { method: "POST", body, credentials: "include" });
  if (response.status === 401) window.dispatchEvent(new CustomEvent(UNAUTHORIZED_EVENT));
  if (!response.ok) throw new ApiError(await readFailure(response), response.status);
  const payload = await response.text();
  return (payload === "" ? undefined : JSON.parse(payload)) as T;
}

export const api = {
  login: (username: string, password: string) =>
    request<User>("auth/login", { method: "POST", ...json({ username, password }) }),
  logout: () => request<void>("auth/logout", { method: "POST" }),
  session: () => request<Session>("auth/session"),
  // Public and unauthenticated: the login screen shows it too.
  version: () => request<BuildInfo>("version"),
  setup: (username: string, password: string) =>
    request<User>("auth/setup", { method: "POST", ...json({ username, password }) }),

  dashboard: () => request<Dashboard>("dashboard"),

  monitors: () => request<Monitor[]>("monitors"),
  monitor: (id: number) => request<Monitor>(`monitors/${id}`),
  createMonitor: (input: MonitorInput) => request<Monitor>("monitors", { method: "POST", ...json(input) }),
  updateMonitor: (id: number, input: MonitorInput) =>
    request<Monitor>(`monitors/${id}`, { method: "PUT", ...json(input) }),
  setMonitorEnabled: (id: number, enabled: boolean) =>
    request<Monitor>(`monitors/${id}/enabled`, { method: "PATCH", ...json({ enabled }) }),
  deleteMonitor: (id: number) => request<void>(`monitors/${id}`, { method: "DELETE" }),
  checkMonitor: (id: number) => request<void>(`monitors/${id}/check`, { method: "POST" }),
  testMonitor: (input: MonitorInput, id?: number) =>
    request<CheckOutcome>("monitors/test", { method: "POST", ...json({ ...input, id }) }),
  results: (id: number, params: { probeId?: string; from?: string; to?: string; limit?: number } = {}) =>
    request<CheckResult[]>(`monitors/${id}/results${query(params)}`),
  series: (id: number, params: { probeId?: string; from?: string; to?: string; bucketSec?: number } = {}) =>
    request<UptimeBucket[]>(`monitors/${id}/series${query(params)}`),
  monitorIncidents: (id: number, limit?: number) => request<Incident[]>(`monitors/${id}/incidents${query({ limit })}`),
  availability: (id: number, params: { probeId?: string; from?: string; to?: string } = {}) =>
    request<Availability>(`monitors/${id}/availability${query(params)}`),
  testMonitorAlert: (id: number) => request<TestAlertResult>(`monitors/${id}/test-alert`, { method: "POST" }),

  channels: () => request<Channel[]>("channels"),
  createChannel: (input: ChannelInput) => request<Channel>("channels", { method: "POST", ...json(input) }),
  updateChannel: (id: number, input: ChannelInput) =>
    request<Channel>(`channels/${id}`, { method: "PUT", ...json(input) }),
  deleteChannel: (id: number) => request<void>(`channels/${id}`, { method: "DELETE" }),
  testChannel: (id: number) => request<ChannelTestResult>(`channels/${id}/test`, { method: "POST" }),

  plugins: () => request<PluginInfo[]>("plugins"),
  plugin: (id: string) => request<PluginDetail>(`plugins/${encodeURIComponent(id)}`),
  // An <img> src, not a fetch: the route is same-origin so the session cookie rides along.
  pluginIconURL: (id: string, version?: string) =>
    `${BASE}/plugins/${encodeURIComponent(id)}/icon${query({ v: version })}`,
  setPluginEnabled: (id: string, enabled: boolean) =>
    request<PluginInfo>(`plugins/${encodeURIComponent(id)}/enabled`, { method: "POST", ...json({ enabled }) }),
  uninstallPlugin: (id: string) => request<void>(`plugins/${encodeURIComponent(id)}`, { method: "DELETE" }),

  market: () => request<Market>("market"),
  installPlugin: (id: string, version?: string) =>
    request<InstallResult>("market/install", { method: "POST", ...json({ id, version }) }),
  upgradePlugin: (id: string) =>
    request<{ plugin: PluginInfo; permissions?: string[] }>("market/upgrade", { method: "POST", ...json({ id }) }),
  rollbackPlugin: (id: string) =>
    request<{ plugin: PluginInfo }>("market/rollback", { method: "POST", ...json({ id }) }),

  statusPages: () => request<StatusPage[]>("status-pages"),
  statusPage: (id: number) => request<StatusPage>(`status-pages/${id}`),
  createStatusPage: (input: StatusPageInput) => request<StatusPage>("status-pages", { method: "POST", ...json(input) }),
  // The whole document goes back every time: groups and monitors are ordered by
  // the order they arrive in.
  updateStatusPage: (id: number, input: StatusPageInput) =>
    request<StatusPage>(`status-pages/${id}`, { method: "PUT", ...json(input) }),
  deleteStatusPage: (id: number) => request<void>(`status-pages/${id}`, { method: "DELETE" }),
  // An <img> src, not a fetch: the route is same-origin so the session cookie rides along.
  statusPageLogoURL: (id: number, version?: string) => `${BASE}/status-pages/${id}/logo${query({ v: version })}`,
  uploadStatusPageLogo: (id: number, file: File) => {
    const body = new FormData();
    body.append("logo", file);
    return upload<StatusPage>(`status-pages/${id}/logo`, body);
  },
  deleteStatusPageLogo: (id: number) => request<void>(`status-pages/${id}/logo`, { method: "DELETE" }),

  apps: () => request<AppListing[]>("apps"),
  app: (id: number) => request<AppListing>(`apps/${id}`),
  createApp: (input: AppListingInput) => request<AppListing>("apps", { method: "POST", ...json(input) }),
  // The whole document goes back every time: categories and alternatives are
  // ordered by the order they arrive in.
  updateApp: (id: number, input: AppListingInput) =>
    request<AppListing>(`apps/${id}`, { method: "PUT", ...json(input) }),
  deleteApp: (id: number) => request<void>(`apps/${id}`, { method: "DELETE" }),
  submitApp: (id: number) => request<AppListing>(`apps/${id}/submit`, { method: "POST" }),
  publishApp: (id: number) => request<AppListing>(`apps/${id}/publish`, { method: "POST" }),
  appIconURL: (id: number, version?: string) => `${BASE}/apps/${id}/icon${query({ v: version })}`,
  uploadAppIcon: (id: number, file: File) => {
    const body = new FormData();
    body.append("icon", file);
    return upload<AppListing>(`apps/${id}/icon`, body);
  },
  deleteAppIcon: (id: number) => request<void>(`apps/${id}/icon`, { method: "DELETE" }),
  uploadAppScreenshot: (id: number, file: File) => {
    const body = new FormData();
    body.append("screenshot", file);
    return upload<AppListing>(`apps/${id}/screenshots`, body);
  },
  deleteAppScreenshot: (id: number, screenshotId: number) =>
    request<void>(`apps/${id}/screenshots/${screenshotId}`, { method: "DELETE" }),
  reorderAppScreenshots: (id: number, ids: number[]) =>
    request<AppListing>(`apps/${id}/screenshots/order`, { method: "POST", ...json({ ids }) }),
  appCategories: () => request<AppCatalogCategory[]>("app-categories"),
  searchApps: (q: string, excludeId = 0) =>
    request<AppAlternativeRef[]>(`apps/search${query({ q, excludeId: excludeId || undefined })}`),

  announcements: (pageId: number) => request<PageAnnouncement[]>(`status-pages/${pageId}/incidents`),
  createAnnouncement: (pageId: number, input: PageAnnouncementInput) =>
    request<PageAnnouncement>(`status-pages/${pageId}/incidents`, { method: "POST", ...json(input) }),
  updateAnnouncement: (pageId: number, id: number, input: PageAnnouncementInput) =>
    request<PageAnnouncement>(`status-pages/${pageId}/incidents/${id}`, { method: "PUT", ...json(input) }),
  deleteAnnouncement: (pageId: number, id: number) =>
    request<void>(`status-pages/${pageId}/incidents/${id}`, { method: "DELETE" }),

  maintenances: () => request<Maintenance[]>("maintenances"),
  maintenance: (id: number) => request<Maintenance>(`maintenances/${id}`),
  createMaintenance: (input: MaintenanceInput) =>
    request<Maintenance>("maintenances", { method: "POST", ...json(input) }),
  updateMaintenance: (id: number, input: MaintenanceInput) =>
    request<Maintenance>(`maintenances/${id}`, { method: "PUT", ...json(input) }),
  deleteMaintenance: (id: number) => request<void>(`maintenances/${id}`, { method: "DELETE" }),

  settings: () => request<Settings>("settings"),
  updateSettings: (settings: Settings) => request<Settings>("settings", { method: "PUT", ...json(settings) }),
  changePassword: (currentPassword: string, newPassword: string) =>
    request<void>("settings/password", { method: "POST", ...json({ currentPassword, newPassword }) }),

  channelDeliveries: (id: number, limit = 20) =>
    request<{ deliveries: NotificationDelivery[] }>(`channels/${id}/deliveries?limit=${limit}`).then(
      (r) => r.deliveries ?? [],
    ),

  tokens: () => request<{ tokens: APIToken[] }>("tokens").then((r) => r.tokens ?? []),
  createToken: (name: string) => request<APITokenCreated>("tokens", { method: "POST", ...json({ name }) }),
  deleteToken: (id: number) => request<void>(`tokens/${id}`, { method: "DELETE" }),

  probes: (window: ProbeWindow = "24h") => request<ProbeSummary[]>(`probes?window=${window}`),
  createProbe: (name: string, location: string) =>
    request<ProbeCreated>("probes", { method: "POST", ...json({ name, location }) }),
  probeDetail: (id: string, window: ProbeWindow = "24h") =>
    request<ProbeDetail>(`probes/${encodeURIComponent(id)}?window=${window}`),
  probeTrend: (id: string, window: ProbeWindow = "24h") =>
    request<ProbeTrend>(`probes/${encodeURIComponent(id)}/trend?window=${window}`),
  updateProbe: (id: string, input: ProbeUpdateInput) =>
    request<Probe>(`probes/${encodeURIComponent(id)}`, { method: "PUT", ...json(input) }),
  deleteProbe: (id: string) => request<void>(`probes/${encodeURIComponent(id)}`, { method: "DELETE" }),
};

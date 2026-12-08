import type {
  Availability,
  Channel,
  ChannelInput,
  ChannelTestResult,
  CheckResult,
  Dashboard,
  Incident,
  InstallResult,
  Market,
  Monitor,
  MonitorInput,
  PluginDetail,
  PluginInfo,
  Probe,
  ProbeCreated,
  Session,
  Settings,
  TestAlertResult,
  UptimeBucket,
  User,
} from "./types";

const BASE = "/api/v1";

// The SPA listens for this so an expired session bounces the user to the login screen from any page.
export const UNAUTHORIZED_EVENT = "bangzi:unauthorized";

class ApiError extends Error {
  readonly status: number;

  constructor(message: string, status: number) {
    super(message);
    this.name = "ApiError";
    this.status = status;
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

async function readError(response: Response): Promise<string> {
  try {
    const body: unknown = await response.json();
    if (body && typeof body === "object" && "error" in body) {
      const message = (body as { error: unknown }).error;
      if (typeof message === "string" && message.length > 0) return message;
    }
  } catch {
    // A non-JSON error body (proxy, panic) still deserves a readable fallback.
  }
  return `HTTP ${response.status}`;
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (init.body !== undefined) headers.set("Content-Type", "application/json");
  const response = await fetch(`${BASE}/${path}`, { ...init, headers, credentials: "include" });
  if (response.status === 401) window.dispatchEvent(new CustomEvent(UNAUTHORIZED_EVENT));
  if (!response.ok) throw new ApiError(await readError(response), response.status);
  if (response.status === 204) return undefined as T;
  // Endpoints such as the manual check answer 202 with no body, so an empty
  // payload must not be handed to JSON.parse.
  const payload = await response.text();
  return (payload === "" ? undefined : JSON.parse(payload)) as T;
}

function json(body: unknown): RequestInit {
  return { body: JSON.stringify(body) };
}

export const api = {
  login: (username: string, password: string) =>
    request<User>("auth/login", { method: "POST", ...json({ username, password }) }),
  logout: () => request<void>("auth/logout", { method: "POST" }),
  session: () => request<Session>("auth/session"),
  setup: (username: string, password: string) =>
    request<User>("auth/setup", { method: "POST", ...json({ username, password }) }),

  dashboard: () => request<Dashboard>("dashboard"),

  monitors: () => request<Monitor[]>("monitors"),
  monitor: (id: number) => request<Monitor>(`monitors/${id}`),
  createMonitor: (input: MonitorInput) => request<Monitor>("monitors", { method: "POST", ...json(input) }),
  updateMonitor: (id: number, input: MonitorInput) => request<Monitor>(`monitors/${id}`, { method: "PUT", ...json(input) }),
  setMonitorEnabled: (id: number, enabled: boolean) =>
    request<Monitor>(`monitors/${id}/enabled`, { method: "PATCH", ...json({ enabled }) }),
  deleteMonitor: (id: number) => request<void>(`monitors/${id}`, { method: "DELETE" }),
  checkMonitor: (id: number) => request<void>(`monitors/${id}/check`, { method: "POST" }),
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
  updateChannel: (id: number, input: ChannelInput) => request<Channel>(`channels/${id}`, { method: "PUT", ...json(input) }),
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
  upgradePlugin: (id: string) => request<{ plugin: PluginInfo }>("market/upgrade", { method: "POST", ...json({ id }) }),
  rollbackPlugin: (id: string) => request<{ plugin: PluginInfo }>("market/rollback", { method: "POST", ...json({ id }) }),

  settings: () => request<Settings>("settings"),
  updateSettings: (settings: Settings) => request<Settings>("settings", { method: "PUT", ...json(settings) }),
  changePassword: (currentPassword: string, newPassword: string) =>
    request<void>("settings/password", { method: "POST", ...json({ currentPassword, newPassword }) }),

  probes: () => request<Probe[]>("probes"),
  createProbe: (name: string, location: string) => request<ProbeCreated>("probes", { method: "POST", ...json({ name, location }) }),
  deleteProbe: (id: string) => request<void>(`probes/${encodeURIComponent(id)}`, { method: "DELETE" }),
};

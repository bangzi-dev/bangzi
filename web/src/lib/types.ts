export type MonitorKind = "http" | "tcp" | "icmp" | "dns" | "push" | "plugin";

export type SecretState = "set" | "unreadable";

export type Monitor = {
  id: number;
  name: string;
  kind: MonitorKind;
  pluginId?: string;
  target: string;
  config: Record<string, unknown>;
  intervalSec: number;
  timeoutSec: number;
  retries: number;
  retryIntervalSec: number;
  channelIds: number[];
  probeIds: string[];
  tags: string[];
  enabled: boolean;
  /** The state of each stored secret path; the values themselves never come back. */
  secrets?: Record<string, SecretState>;
  createdAt: string;
  updatedAt: string;
};

export type MonitorInput = Omit<Monitor, "id" | "createdAt" | "updatedAt" | "secrets">;

export type CheckStatus = "pending" | "up" | "down";

export type MonitorState = {
  monitorId: number;
  probeId: string;
  status: CheckStatus;
  consecutiveFailures: number;
  lastCheckAt?: string;
  lastLatencyMs?: number;
  lastMessage?: string;
};

export type MonitorCard = Monitor & {
  states: MonitorState[];
  uptime24h: number;
  avgLatency24h?: number;
};

export type CheckResult = {
  id: number;
  monitorId: number;
  probeId: string;
  at: string;
  ok: boolean;
  latencyMs?: number;
  statusCode?: number;
  message?: string;
};

export type UptimeBucket = {
  start: string;
  total: number;
  ok: number;
  avgLatencyMs?: number;
  uptimeRatio: number;
};

export type Incident = {
  id: number;
  monitorId: number;
  probeId: string;
  startedAt: string;
  resolvedAt?: string;
  consecutiveFailures: number;
  lastError?: string;
};

export type ChannelType = "webhook" | "plugin";

export type Channel = {
  id: number;
  name: string;
  type: ChannelType;
  pluginId?: string;
  config: Record<string, unknown>;
  enabled: boolean;
  /** The state of each stored secret path; the values themselves never come back. */
  secrets?: Record<string, SecretState>;
  createdAt: string;
  updatedAt: string;
};

export type ChannelInput = Omit<Channel, "id" | "createdAt" | "updatedAt" | "secrets">;

export type PluginKind = "notifier" | "check" | "theme";
export type PluginSource = "official" | "community" | "local";

export type PluginInfo = {
  id: string;
  kind: PluginKind;
  version: string;
  source: PluginSource;
  enabled: boolean;
  failureCount: number;
  lastError?: string;
  installedAt: string;
  updatedAt: string;
};

export type Manifest = {
  id: string;
  name: string;
  version: string;
  hostApiVersion: string;
  kind: string;
  description: string;
  author?: string;
  homepage?: string;
  entry?: string;
  permissions: { network: string[] };
  configSchema?: Record<string, unknown>;
  timeoutMs?: number;
};

export type PluginDetail = PluginInfo & {
  manifest: Manifest;
  permissions: { network: string[] };
  configSchema?: Record<string, unknown>;
  installedVersions: string[];
};

export type MarketEntry = {
  id: string;
  name: string;
  version: string;
  description: string;
  author: string;
  npmPackage: string;
  source: "official" | "community";
  kind: string;
  hostApiVersion: string;
  homepage?: string;
  installedVersion?: string;
  updateAvailable: boolean;
};

// One address the server tried when it could not load the market index.
export type MarketAttempt = {
  url: string;
  reason: string;
  status?: number;
};

export type Market = {
  plugins: MarketEntry[];
  indexUrl: string;
  registryUrl: string;
};

export type Settings = {
  pluginRegistry: string;
  indexUrl: string;
  retentionDays: number;
  timezone: string;
  statusPageEnabled: boolean;
  statusPagePassword: string;
  allowIndexing: boolean;
  activeTheme: string;
};

export type Probe = {
  id: string;
  name: string;
  location: string;
  version?: string;
  protocolVersion: number;
  enabled: boolean;
  lastSeenAt?: string;
  createdAt: string;
};

export type User = { id: number; username: string };

export type Session = {
  authenticated: boolean;
  user?: User;
  setupRequired: boolean;
};

export type Dashboard = { monitors: MonitorCard[]; incidents: Incident[] };

export type ChannelTestResult = { ok: boolean; message: string };

export type InstallResult = { plugin: PluginInfo; permissions: string[] };

export type ProbeCreated = { probe: Probe; token: string };

export type TimeRange = "1h" | "24h" | "7d" | "30d";

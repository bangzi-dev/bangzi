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
  /** Minutes between still-down reminders; 0 sends the state change once. */
  remindAfterMin: number;
  /** How locations combine into one verdict: "any", "all" or "quorum:N". */
  probePolicy: string;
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
  /** When the monitor last became up at this probe; absent while it is down. */
  upSince?: string;
};

/** The phases of one HTTP check; absent for kinds and probes that measure none. */
export type CheckPhases = {
  dnsMs?: number;
  connectMs?: number;
  tlsMs?: number;
  transferMs?: number;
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
  phases?: CheckPhases;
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
  /** The manifest's readable name; empty when the manifest cannot be read. */
  name?: string;
  /** The manifest's localization table, forwarded for the console to resolve. */
  i18n?: PluginI18n;
  kind: PluginKind;
  version: string;
  source: PluginSource;
  enabled: boolean;
  failureCount: number;
  lastError?: string;
  installedAt: string;
  updatedAt: string;
};

// A plugin's optional localized labels, keyed by locale tag. The English is the
// root fields rather than an `en` entry, so a locale only ever overrides what its
// author translated and anything it omits falls back to that.
export type PluginI18n = {
  [locale: string]: {
    name?: string;
    description?: string;
    config?: Record<string, { title?: string; description?: string }>;
  };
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
  icon?: string;
  entry?: string;
  // An endpoint-scoped manifest omits network entirely; the detail payload
  // below always carries it (as an empty list) for the console.
  permissions: { network?: string[]; endpointFields?: { host: string; port: string } };
  configSchema?: Record<string, unknown>;
  timeoutMs?: number;
  i18n?: PluginI18n;
};

export type PluginDetail = PluginInfo & {
  manifest: Manifest;
  permissions: { network: string[]; endpointFields?: { host: string; port: string } };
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
  /** Network hosts the index declares the manifest will request, when it declares any. */
  permissions?: string[];
  // The index's table for a plugin nobody has installed yet, so there is no
  // manifest to read it from.
  i18n?: PluginI18n;
  iconUrl?: string;
  installedVersion?: string;
  updateAvailable: boolean;
  /** The index does not pin this artifact with a sha256, so it installed unpinned. */
  unverified: boolean;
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

export type StatusPageColorScheme = "auto" | "light" | "dark";
export type StatusPageBarMode = "daily" | "beats";
export type StatusPageAnalyticsType = "" | "google" | "umami" | "plausible" | "matomo" | "rybbit";

/** One monitor as it appears on one page; the name and the link are per page. */
export type StatusPageMonitor = {
  monitorId: number;
  customName: string;
  linkUrl: string;
};

export type StatusPageGroup = {
  name: string;
  visible: boolean;
  monitors: StatusPageMonitor[];
};

export type StatusPage = {
  id: number;
  slug: string;
  title: string;
  description: string;
  footerText: string;
  /** Empty means the built-in theme. */
  themeId: string;
  colorScheme: StatusPageColorScheme;
  published: boolean;
  searchEngineIndex: boolean;
  /** The password itself is never returned. */
  hasPassword: boolean;
  showTags: boolean;
  showPoweredBy: boolean;
  showCertificateExpiry: boolean;
  showOnlyLastHeartbeat: boolean;
  barMode: StatusPageBarMode;
  barDays: number;
  /** "local", "all", or a comma separated list of probe ids. */
  probeScope: string;
  autoRefreshSec: number;
  customCss: string;
  analyticsType: StatusPageAnalyticsType;
  analyticsId: string;
  analyticsScriptUrl: string;
  rssTitle: string;
  /** "auto" follows the visitor's Accept-Language header. */
  language: string;
  hasLogo: boolean;
  /** The public page, "/status/{slug}". */
  url: string;
  groups: StatusPageGroup[];
  domains: string[];
  createdAt: string;
  updatedAt: string;
};

/**
 * The document a page is saved with. An empty password keeps the stored one;
 * clearPassword removes it.
 */
export type StatusPageInput = Omit<StatusPage, "id" | "hasPassword" | "hasLogo" | "url" | "createdAt" | "updatedAt"> & {
  password: string;
  clearPassword: boolean;
};

export type AppStatus = "draft" | "pending" | "published" | "rejected" | "archived";

export type AppPricing = "" | "free" | "freemium" | "one_time" | "subscription";

/** One section of the submission form, in form order. */
export type AppListingSection =
  "about" | "media" | "distribution" | "pricing" | "categories" | "alternatives" | "social" | "deal" | "badge";

export type AppCategoryRef = {
  id: number;
  slug: string;
  name: string;
  icon: string;
  isMain: boolean;
  position: number;
};

/** One entry of the shared category catalogue the picker offers. */
export type AppCatalogCategory = {
  id: number;
  slug: string;
  name: string;
  icon: string;
  sortOrder: number;
};

export type AppAlternativeRef = {
  id: number;
  slug: string;
  name: string;
  position: number;
};

export type AppSocialLink = {
  platform: string;
  value: string;
  position: number;
};

export type AppScreenshotMeta = {
  id: number;
  position: number;
  mime: string;
  width: number;
  height: number;
  sizeBytes: number;
  url: string;
};

export type AppListing = {
  id: number;
  slug: string;
  name: string;
  tagline: string;
  description: string;
  developer: string;
  status: AppStatus;
  hasIcon: boolean;
  iconUrl?: string;
  iconWidth: number;
  iconHeight: number;
  videoUrl: string;
  website: string;
  appgalleryUrl: string;
  pricing: AppPricing;
  languages: string[];
  devices: string[];
  isOpenSource: boolean;
  githubUrl: string;
  worksOffline: boolean;
  discountOffer: string;
  discountCode: string;
  /** "" when the deal has no end date. */
  discountEndsOn: string;
  discountActive: boolean;
  badgeEnabled: boolean;
  badgeTheme: string;
  categories: AppCategoryRef[];
  alternatives: AppAlternativeRef[];
  socialLinks: AppSocialLink[];
  screenshots: AppScreenshotMeta[];
  /** Form-section completeness, keyed by section id. */
  sections: Record<AppListingSection, boolean>;
  canPublish: boolean;
  submittedAt?: string;
  publishedAt?: string;
  createdAt: string;
  updatedAt: string;
};

/** The document the submission form saves. Media and identity have their own routes. */
export type AppListingInput = {
  name: string;
  tagline: string;
  description: string;
  developer: string;
  videoUrl: string;
  website: string;
  appgalleryUrl: string;
  pricing: AppPricing;
  languages: string[];
  devices: string[];
  isOpenSource: boolean;
  githubUrl: string;
  worksOffline: boolean;
  discountOffer: string;
  discountCode: string;
  discountEndsOn: string;
  badgeEnabled: boolean;
  badgeTheme: string;
  categoryIds: number[];
  mainCategoryId: number;
  alternativeIds: number[];
  socialLinks: { platform: string; value: string }[];
};

export type Settings = {
  pluginRegistry: string;
  indexUrl: string;
  retentionDays: number;
  timezone: string;
  /** The status page /status opens on; empty means the first one. */
  entryPageSlug: string;
  /** Whether /metrics is served; it always needs an API token. */
  metricsEnabled: boolean;
  /** Whether the console may ask api.github.com for the newest release. */
  updateCheckEnabled: boolean;
  /** How long resolved incidents are kept; 0 keeps them forever. */
  incidentRetentionDays: number;
};

export type AnnouncementStyle = "info" | "warning" | "danger" | "success";

/** An incident an operator writes on a page, as opposed to one a check opens. */
export type PageAnnouncement = {
  id: number;
  statusPageId: number;
  title: string;
  content: string;
  style: AnnouncementStyle;
  pinned: boolean;
  active: boolean;
  startedAt: string;
  endedAt?: string;
  createdAt: string;
  updatedAt: string;
};

export type PageAnnouncementInput = Omit<PageAnnouncement, "id" | "statusPageId" | "createdAt" | "updatedAt">;

export type MaintenanceStrategy = "manual" | "single" | "recurring";
export type MaintenanceRecurrence = "" | "daily" | "weekly" | "monthly";

export type Maintenance = {
  id: number;
  title: string;
  description: string;
  strategy: MaintenanceStrategy;
  active: boolean;
  /** Whether the window covers the moment the list was read. */
  running: boolean;
  startAt: string | null;
  endAt: string | null;
  timezone: string;
  recurrence: MaintenanceRecurrence;
  weekdays: number[];
  dayOfMonth: number;
  windowStart: string;
  windowEnd: string;
  monitorIds: number[];
  statusPageIds: number[];
  createdAt: string;
  updatedAt: string;
};

export type MaintenanceInput = Omit<Maintenance, "id" | "running" | "createdAt" | "updatedAt">;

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

/** The look-back windows probe aggregates support, shared by the list,
 *  detail and trend endpoints. */
export type ProbeWindow = "24h" | "7d" | "30d";

/** A probe plus the observations shown beside it in the list: assignment and
 *  current-state counts, and the checks it reported in the selected window.
 *  The rate and latency fields are absent when it reported nothing there. */
export type ProbeSummary = Probe & {
  window: ProbeWindow;
  outdated: boolean;
  assignedMonitors: number;
  upMonitors: number;
  downMonitors: number;
  checks: number;
  ok: number;
  successRate?: number;
  avgLatencyMs?: number;
  lastResultAt?: string;
};

/** One monitor assigned to a probe, as that probe last reported it. */
export type ProbeMonitor = {
  monitorId: number;
  name: string;
  enabled: boolean;
  status: CheckStatus;
  /** When the open incident at this probe started; present only while down. */
  downSince?: string;
  lastCheckAt?: string;
  lastLatencyMs?: number;
  lastMessage?: string;
};

export type ProbeDetail = ProbeSummary & {
  monitors: ProbeMonitor[];
};

/** One bucket of a probe's trend series; empty buckets arrive zero-filled. */
export type ProbeTrendPoint = {
  start: string;
  total: number;
  ok: number;
  avgLatencyMs?: number;
};

export type ProbeTrend = {
  probeId: string;
  window: ProbeWindow;
  bucket: "hour" | "day";
  points: ProbeTrendPoint[];
};

/** A partial probe edit: absent fields keep their stored values. */
export type ProbeUpdateInput = {
  name?: string;
  location?: string;
  enabled?: boolean;
};

export type User = { id: number; username: string };

export type Session = {
  authenticated: boolean;
  user?: User;
  setupRequired: boolean;
};

/** The build a deployment is running; commit and date are absent outside a release. */
export type BuildInfo = {
  // The bare form the CLI prints ("0.0.1"); see GET /api/v1/version.
  version: string;
  // The same release as a tag ("v0.0.1"), absent for a source build. Printing
  // this when it exists is the whole version contract; nothing is guessed.
  tag?: string;
  commit?: string;
  date?: string;
  // Present only when the operator turned the update check on and GitHub
  // answered. `hasUpdate` is the verdict; the two tags are what to show and
  // link to.
  latest?: string;
  latestTag?: string;
  updateURL?: string;
  hasUpdate?: boolean;
};

export type Dashboard = { monitors: MonitorCard[]; incidents: Incident[] };

export type ChannelTestResult = { ok: boolean; message: string };

export type InstallResult = { plugin: PluginInfo; permissions: string[] };

export type ProbeCreated = { probe: Probe; token: string };

// The secret is present only in the response that created the token.
export type NotificationDelivery = {
  id: number;
  channelId: number;
  monitorId: number;
  monitorName?: string;
  eventType: string;
  at: string;
  attempts: number;
  ok: boolean;
  error?: string;
};

export type APIToken = {
  id: number;
  name: string;
  createdAt: string;
  lastUsedAt?: string;
  expiresAt?: string;
};

export type APITokenCreated = { apiToken: APIToken; token: string };

export type TimeRange = "1h" | "24h" | "7d" | "30d";

export type AvailabilityKey = "today" | "7d" | "30d" | "365d" | "all";

export type AvailabilityRow = {
  key: AvailabilityKey | "custom";
  from: string;
  to: string;
  total: number;
  ok: number;
  availability: number;
  downtimeSec: number;
  incidents: number;
  longestIncidentSec?: number;
  avgIncidentSec?: number;
};

export type Availability = {
  generatedAt: string;
  probeId: string;
  rows: AvailabilityRow[];
  custom?: AvailabilityRow;
};

/** One check run's verdict, as returned by the draft-test endpoint. */
export type CheckOutcome = {
  ok: boolean;
  latencyMs: number;
  statusCode?: number;
  message?: string;
  phases?: CheckPhases;
  warning?: string;
};

export type TestAlertResult = {
  ok: boolean;
  message: string;
  results?: Array<{ channelId: number; name: string; ok: boolean; message?: string }>;
};

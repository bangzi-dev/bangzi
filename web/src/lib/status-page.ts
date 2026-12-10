import type { StatusPage, StatusPageInput } from "./types";

/** Radix Select reserves the empty string, so "nothing chosen" needs its own value. */
export const NONE = "__none__";

/** The shape a page is created with before anything is configured. */
export function emptyStatusPageInput(): StatusPageInput {
  return {
    slug: "",
    title: "",
    description: "",
    footerText: "",
    themeId: "",
    colorScheme: "auto",
    published: true,
    searchEngineIndex: false,
    showTags: false,
    showPoweredBy: true,
    showCertificateExpiry: false,
    showOnlyLastHeartbeat: false,
    barMode: "daily",
    barDays: 30,
    probeScope: "local",
    autoRefreshSec: 60,
    customCss: "",
    analyticsType: "",
    analyticsId: "",
    analyticsScriptUrl: "",
    rssTitle: "",
    language: "auto",
    groups: [{ name: "", visible: true, monitors: [] }],
    domains: [],
    password: "",
    clearPassword: false,
  };
}

/** A saved page as the editable document, without the fields the server owns. */
export function toStatusPageInput(page: StatusPage): StatusPageInput {
  return {
    slug: page.slug,
    title: page.title,
    description: page.description,
    footerText: page.footerText,
    themeId: page.themeId,
    colorScheme: page.colorScheme,
    published: page.published,
    searchEngineIndex: page.searchEngineIndex,
    showTags: page.showTags,
    showPoweredBy: page.showPoweredBy,
    showCertificateExpiry: page.showCertificateExpiry,
    showOnlyLastHeartbeat: page.showOnlyLastHeartbeat,
    barMode: page.barMode,
    barDays: page.barDays,
    probeScope: page.probeScope,
    autoRefreshSec: page.autoRefreshSec,
    customCss: page.customCss,
    analyticsType: page.analyticsType,
    analyticsId: page.analyticsId,
    analyticsScriptUrl: page.analyticsScriptUrl,
    rssTitle: page.rssTitle,
    language: page.language || "auto",
    groups: page.groups,
    domains: page.domains,
    password: "",
    clearPassword: false,
  };
}

/** A first guess at the address of a page, which the operator can still edit. */
export function slugFromName(name: string): string {
  return name
    .toLowerCase()
    .normalize("NFKD")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 63);
}

export function monitorCount(page: StatusPage): number {
  return page.groups.reduce((total, group) => total + group.monitors.length, 0);
}

/** A stable key for a locally edited group or monitor, so drag and drop has an identity. */
let keyCounter = 0;

export function nextKey(prefix: string): string {
  keyCounter += 1;
  return `${prefix}-${keyCounter}`;
}

export type DraftMonitor = {
  key: string;
  monitorId: number;
  customName: string;
  linkUrl: string;
};

export type DraftGroup = {
  key: string;
  name: string;
  visible: boolean;
  monitors: DraftMonitor[];
};

export function toDraftGroups(page: StatusPage): DraftGroup[] {
  return page.groups.map((group) => ({
    key: nextKey("group"),
    name: group.name,
    visible: group.visible,
    monitors: group.monitors.map((entry) => ({
      key: nextKey("monitor"),
      monitorId: entry.monitorId,
      customName: entry.customName,
      linkUrl: entry.linkUrl,
    })),
  }));
}

export function fromDraftGroups(groups: DraftGroup[]) {
  return groups.map((group) => ({
    name: group.name,
    visible: group.visible,
    monitors: group.monitors.map(({ monitorId, customName, linkUrl }) => ({ monitorId, customName, linkUrl })),
  }));
}

/** The probes a scope names, which is empty for "local" and "all". */
export function scopeProbes(scope: string): string[] {
  if (scope === "" || scope === "local" || scope === "all") return [];
  return scope
    .split(",")
    .map((part) => part.trim())
    .filter((part) => part !== "");
}

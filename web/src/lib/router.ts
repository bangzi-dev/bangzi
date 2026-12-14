export type Route =
  | { name: "overview" }
  | { name: "monitors" }
  | { name: "monitor"; id: number }
  | { name: "monitor-new"; kind?: string; cloneId?: number }
  | { name: "monitor-edit"; id: number }
  | { name: "channels" }
  | { name: "plugins" }
  | { name: "probes" }
  | { name: "status-pages" }
  | { name: "maintenance" }
  | { name: "status-page"; id: number }
  | { name: "settings" };

const STATIC: Record<string, Route["name"]> = {
  "": "overview",
  "/": "overview",
  "/monitors": "monitors",
  "/channels": "channels",
  "/plugins": "plugins",
  "/probes": "probes",
  "/status-pages": "status-pages",
  "/maintenance": "maintenance",
  "/settings": "settings",
};

const MONITOR_KINDS = ["http", "tcp", "icmp", "dns", "push", "plugin"];

export function parseRoute(hash: string): Route {
  const raw = hash.replace(/^#/, "");
  const queryIndex = raw.indexOf("?");
  const path = queryIndex >= 0 ? raw.slice(0, queryIndex) : raw;
  const query = new URLSearchParams(queryIndex >= 0 ? raw.slice(queryIndex + 1) : "");
  if (path in STATIC) return { name: STATIC[path] } as Route;
  if (path === "/monitors/new") {
    const route: Route = { name: "monitor-new" };
    const kind = query.get("kind");
    if (kind && MONITOR_KINDS.includes(kind)) route.kind = kind;
    const clone = Number(query.get("clone"));
    if (Number.isInteger(clone) && clone > 0) route.cloneId = clone;
    return route;
  }
  const monitorEdit = /^\/monitors\/(\d+)\/edit$/.exec(path);
  if (monitorEdit) return { name: "monitor-edit", id: Number(monitorEdit[1]) };
  const monitor = /^\/monitors\/(\d+)$/.exec(path);
  if (monitor) return { name: "monitor", id: Number(monitor[1]) };
  const statusPage = /^\/status-pages\/(\d+)$/.exec(path);
  if (statusPage) return { name: "status-page", id: Number(statusPage[1]) };
  return { name: "overview" };
}

export function routePath(route: Route): string {
  switch (route.name) {
    case "monitor":
      return `/monitors/${route.id}`;
    case "monitor-new": {
      const params = new URLSearchParams();
      if (route.cloneId !== undefined) params.set("clone", String(route.cloneId));
      if (route.kind !== undefined) params.set("kind", route.kind);
      const suffix = params.toString();
      return suffix ? `/monitors/new?${suffix}` : "/monitors/new";
    }
    case "monitor-edit":
      return `/monitors/${route.id}/edit`;
    case "status-page":
      return `/status-pages/${route.id}`;
    case "overview":
      return "/";
    default:
      return `/${route.name}`;
  }
}

export function routeHref(route: Route): string {
  return `#${routePath(route)}`;
}

export function navigate(route: Route): void {
  const href = routeHref(route);
  if (window.location.hash === href) return;
  // pushState changes the hash without firing hashchange and — unlike an
  // anchor click or a location.hash assignment — without the browser
  // scrolling the current page to the (nonexistent) fragment target first.
  // Scrolling to the top is left to the router once the new page has painted.
  window.history.pushState(null, "", href);
  window.dispatchEvent(new HashChangeEvent("hashchange"));
}

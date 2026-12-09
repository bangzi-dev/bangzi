export type Route =
  | { name: "overview" }
  | { name: "monitors" }
  | { name: "monitor"; id: number }
  | { name: "channels" }
  | { name: "plugins" }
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
  "/status-pages": "status-pages",
  "/maintenance": "maintenance",
  "/settings": "settings",
};

export function parseRoute(hash: string): Route {
  const path = hash.replace(/^#/, "").split("?")[0] ?? "";
  if (path in STATIC) return { name: STATIC[path] } as Route;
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
  window.location.hash = routePath(route);
}

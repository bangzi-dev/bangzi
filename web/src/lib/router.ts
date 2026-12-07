export type Route =
  | { name: "overview" }
  | { name: "monitors" }
  | { name: "monitor"; id: number }
  | { name: "channels" }
  | { name: "plugins" }
  | { name: "settings" };

const STATIC: Record<string, Route["name"]> = {
  "": "overview",
  "/": "overview",
  "/monitors": "monitors",
  "/channels": "channels",
  "/plugins": "plugins",
  "/settings": "settings",
};

export function parseRoute(hash: string): Route {
  const path = hash.replace(/^#/, "").split("?")[0] ?? "";
  if (path in STATIC) return { name: STATIC[path] } as Route;
  const detail = /^\/monitors\/(\d+)$/.exec(path);
  if (detail) return { name: "monitor", id: Number(detail[1]) };
  return { name: "overview" };
}

export function routePath(route: Route): string {
  return route.name === "monitor" ? `/monitors/${route.id}` : route.name === "overview" ? "/" : `/${route.name}`;
}

export function routeHref(route: Route): string {
  return `#${routePath(route)}`;
}

export function navigate(route: Route): void {
  window.location.hash = routePath(route);
}

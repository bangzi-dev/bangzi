import { useSyncExternalStore } from "react";
import { parseRoute, type Route } from "./router";

function subscribe(onChange: () => void): () => void {
  window.addEventListener("hashchange", onChange);
  // Traversing pushState entries fires popstate (and usually hashchange);
  // listening to both keeps the route in sync either way.
  window.addEventListener("popstate", onChange);
  return () => {
    window.removeEventListener("hashchange", onChange);
    window.removeEventListener("popstate", onChange);
  };
}

// The hash string is the external store snapshot; parsing is cheap and keeps the store identity stable.
export function useRoute(): Route {
  const hash = useSyncExternalStore(
    subscribe,
    () => window.location.hash,
    () => "",
  );
  return parseRoute(hash);
}

import type { AnchorHTMLAttributes, MouseEvent } from "react";
import { navigate, routeHref, type Route } from "@/lib/router";

// An internal link that navigates in-page: a plain click is intercepted and
// routed through history.pushState, so the browser never performs its
// default fragment scroll on the page that is about to be replaced.
// Modified clicks (new tab/window) and clicks a consumer already prevented
// (e.g. an unsaved-changes confirmation) keep their default behavior.
export function RouteLink({ route, onClick, ...props }: { route: Route } & AnchorHTMLAttributes<HTMLAnchorElement>) {
  const handleClick = (event: MouseEvent<HTMLAnchorElement>) => {
    onClick?.(event);
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    navigate(route);
  };
  return <a href={routeHref(route)} onClick={handleClick} {...props} />;
}

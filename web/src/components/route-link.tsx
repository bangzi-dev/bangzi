import type { AnchorHTMLAttributes, MouseEvent } from "react";
import { navigate, routeHref, type Route } from "@/lib/router";

// An internal link that navigates in-page: a plain click is intercepted and
// routed through history.pushState, so the browser never performs its
// default fragment scroll on the page that is about to be replaced.
// Modified clicks (new tab/window) and clicks a consumer already prevented
// (e.g. an unsaved-changes confirmation) keep their default behavior.
type ClickLike = Pick<MouseEvent<HTMLAnchorElement>, "button" | "metaKey" | "ctrlKey" | "shiftKey" | "altKey">;

// Only a plain left click becomes an in-page navigation; modified clicks
// keep their native meaning (new tab/window, etc.).
export function isPlainLeftClick(event: ClickLike): boolean {
  return event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey;
}

export function RouteLink({ route, onClick, ...props }: { route: Route } & AnchorHTMLAttributes<HTMLAnchorElement>) {
  const handleClick = (event: MouseEvent<HTMLAnchorElement>) => {
    onClick?.(event);
    if (event.defaultPrevented || !isPlainLeftClick(event)) return;
    event.preventDefault();
    navigate(route);
  };
  return <a href={routeHref(route)} onClick={handleClick} {...props} />;
}

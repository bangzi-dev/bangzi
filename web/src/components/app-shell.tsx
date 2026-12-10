import { Activity, Bell, CalendarClock, Globe, Languages, LayoutDashboard, LogOut, Moon, Plug, Settings, Sun } from "lucide-react";
import type { ReactNode } from "react";
import { BrandMark } from "@/components/brand";
import { cn } from "@/lib/utils";
import { formatBuildDetail, formatBuildVersion } from "@/lib/format";
import { routeHref, type Route } from "@/lib/router";
import type { TranslationKey } from "@/lib/i18n";
import type { BuildInfo, User } from "@/lib/types";
import { useI18n } from "@/lib/use-i18n";
import { useTheme } from "next-themes";
import { Button } from "./ui/button";

const NAV: ReadonlyArray<{ route: Route; label: TranslationKey; icon: typeof Activity }> = [
  { route: { name: "overview" }, label: "nav.overview", icon: LayoutDashboard },
  { route: { name: "monitors" }, label: "nav.monitors", icon: Activity },
  { route: { name: "channels" }, label: "nav.channels", icon: Bell },
  { route: { name: "plugins" }, label: "nav.plugins", icon: Plug },
  { route: { name: "status-pages" }, label: "nav.statusPages", icon: Globe },
  { route: { name: "maintenance" }, label: "nav.maintenance", icon: CalendarClock },
  { route: { name: "settings" }, label: "nav.settings", icon: Settings },
];

function isActive(current: Route, target: Route): boolean {
  if (current.name === "monitor") return target.name === "monitors";
  if (current.name === "status-page") return target.name === "status-pages";
  return current.name === target.name;
}

export function AppShell({
  route,
  user,
  build,
  onLogout,
  children,
}: {
  route: Route;
  user?: User;
  build?: BuildInfo | null;
  onLogout: () => void;
  children: ReactNode;
}) {
  const { t, language, setLanguage } = useI18n();
  const { resolvedTheme, setTheme } = useTheme();
  const dark = resolvedTheme === "dark";
  const toggle = () => setTheme(dark ? "light" : "dark");
  // Rendered in the footer rather than behind a menu: "which version are you
  // running" is the first question in every bug report, and a tooltip carries
  // the commit hash for the follow-up.
  const buildLabel = formatBuildVersion(build);
  const buildDetail = formatBuildDetail(build);
  const buildBadge = buildLabel ? (
    <span
      // shrink-0 in the mobile header, where the lockup text is what truncates:
      // a version that collapses to "…" answers nothing.
      className="shrink-0 truncate px-1 text-[10px] leading-4 text-muted-foreground/80"
      title={buildDetail}
    >
      {buildLabel}
    </span>
  ) : null;

  const nav = (
    <nav className="flex gap-1 overflow-x-auto lg:flex-1 lg:flex-col">
      {NAV.map((item) => {
        const Icon = item.icon;
        const active = isActive(route, item.route);
        return (
          <a
            key={item.route.name}
            href={routeHref(item.route)}
            aria-current={active ? "page" : undefined}
            className={cn(
              "flex items-center gap-2.5 rounded-xl px-3 py-2 text-sm whitespace-nowrap transition-colors",
              active
                ? "bg-brand-soft font-medium text-brand-ink"
                : "text-muted-foreground hover:bg-muted hover:text-foreground",
            )}
          >
            <Icon className={cn("size-4 shrink-0", active && "text-brand")} />
            {t(item.label)}
          </a>
        );
      })}
    </nav>
  );

  const utilities = (
    <>
      <Button
        variant="ghost"
        size="icon-sm"
        onClick={() => setLanguage(language === "zh" ? "en" : "zh")}
        aria-label={t("lang.toggle")}
        title={t("lang.toggle")}
      >
        <Languages />
      </Button>
      <Button variant="ghost" size="icon-sm" onClick={toggle} aria-label={t("theme.toggle")} title={t("theme.toggle")}>
        {dark ? <Sun /> : <Moon />}
      </Button>
      <Button variant="ghost" size="icon-sm" onClick={onLogout} aria-label={t("action.logout")} title={t("action.logout")}>
        <LogOut />
      </Button>
    </>
  );

  const lockup = (
    <a href={routeHref({ name: "overview" })} className="flex min-w-0 items-center gap-2.5">
      <BrandMark />
      <span className="flex min-w-0 flex-col leading-tight">
        <span className="truncate text-sm font-semibold tracking-tight">{t("app.name")}</span>
        <span className="truncate text-[11px] text-muted-foreground">{t("app.tagline")}</span>
      </span>
    </a>
  );

  return (
    <div className="flex min-h-dvh flex-col lg:flex-row">
      <aside className="hidden lg:flex lg:w-64 lg:shrink-0 lg:p-4">
        <div className="panel-shadow sticky top-4 flex h-[calc(100dvh-2rem)] w-full flex-col gap-5 rounded-2xl bg-card p-3 ring-1 ring-border/60">
          <div className="px-2 pt-1">{lockup}</div>
          {nav}
          <div className="rounded-xl bg-muted/60 px-2 py-1.5">
            <div className="flex items-center justify-between gap-1">
              <span className="truncate px-1 text-xs text-muted-foreground">{user?.username}</span>
              <div className="flex shrink-0 items-center">{utilities}</div>
            </div>
            <div className="flex">{buildBadge}</div>
          </div>
        </div>
      </aside>

      <header className="flex flex-col gap-3 border-b border-border/60 bg-card/80 px-4 py-3 backdrop-blur lg:hidden">
        <div className="flex items-center justify-between gap-2">
          {lockup}
          <div className="flex min-w-0 items-center">
            {buildBadge}
            {utilities}
          </div>
        </div>
        {nav}
      </header>

      <main className="mx-auto w-full max-w-[1240px] min-w-0 flex-1 space-y-6 px-4 py-6 sm:px-6 lg:px-10 lg:py-8">
        {children}
      </main>
    </div>
  );
}

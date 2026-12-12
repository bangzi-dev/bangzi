import {
  Activity,
  AppWindow,
  Bell,
  CalendarClock,
  Check,
  Globe,
  Languages,
  LayoutDashboard,
  LogOut,
  Moon,
  Plug,
  Radio,
  Settings,
  Sun,
} from "lucide-react";
import type { ReactNode } from "react";
import { BrandMark } from "@/components/brand";
import { BuildBadge } from "@/components/build-badge";
import { cn } from "@/lib/utils";
import { RouteLink } from "@/components/route-link";
import { type Route } from "@/lib/router";
import { LANGUAGES, type TranslationKey } from "@/lib/i18n";
import type { BuildInfo, User } from "@/lib/types";
import { useI18n } from "@/lib/use-i18n";
import { useTheme } from "next-themes";
import { Button } from "./ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "./ui/dropdown-menu";

const NAV: ReadonlyArray<{ route: Route; label: TranslationKey; icon: typeof Activity }> = [
  { route: { name: "overview" }, label: "nav.overview", icon: LayoutDashboard },
  { route: { name: "monitors" }, label: "nav.monitors", icon: Activity },
  { route: { name: "channels" }, label: "nav.channels", icon: Bell },
  { route: { name: "plugins" }, label: "nav.plugins", icon: Plug },
  { route: { name: "probes" }, label: "nav.probes", icon: Radio },
  { route: { name: "status-pages" }, label: "nav.statusPages", icon: Globe },
  { route: { name: "apps" }, label: "nav.apps", icon: AppWindow },
  { route: { name: "maintenance" }, label: "nav.maintenance", icon: CalendarClock },
  { route: { name: "settings" }, label: "nav.settings", icon: Settings },
];

function isActive(current: Route, target: Route): boolean {
  if (current.name === "monitor") return target.name === "monitors";
  if (current.name === "status-page") return target.name === "status-pages";
  if (current.name === "app") return target.name === "apps";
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
  // running" is the first question in every bug report. BuildBadge keeps the
  // commit hash reachable without a mouse.
  const buildBadge = <BuildBadge build={build} />;

  const nav = (
    <nav className="flex gap-1 overflow-x-auto lg:flex-1 lg:flex-col">
      {NAV.map((item) => {
        const Icon = item.icon;
        const active = isActive(route, item.route);
        return (
          <RouteLink
            key={item.route.name}
            route={item.route}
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
          </RouteLink>
        );
      })}
    </nav>
  );

  const utilities = (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={<Button variant="ghost" size="icon-sm" aria-label={t("lang.toggle")} title={t("lang.toggle")} />}
        >
          <Languages />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-auto min-w-44">
          {LANGUAGES.map((option) => (
            <DropdownMenuItem key={option.code} className="whitespace-nowrap" onClick={() => setLanguage(option.code)}>
              <Check className={cn("size-4", option.code !== language && "opacity-0")} />
              {option.name}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      <Button variant="ghost" size="icon-sm" onClick={toggle} aria-label={t("theme.toggle")} title={t("theme.toggle")}>
        {dark ? <Sun /> : <Moon />}
      </Button>
      <Button
        variant="ghost"
        size="icon-sm"
        onClick={onLogout}
        aria-label={t("action.logout")}
        title={t("action.logout")}
      >
        <LogOut />
      </Button>
    </>
  );

  const lockup = (
    <RouteLink route={{ name: "overview" }} className="flex min-w-0 items-center gap-2.5">
      <BrandMark />
      <span className="flex min-w-0 flex-col leading-tight">
        <span className="truncate text-sm font-semibold tracking-tight">{t("app.name")}</span>
        <span className="truncate text-[11px] text-muted-foreground">{t("app.tagline")}</span>
      </span>
    </RouteLink>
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

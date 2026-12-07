import { Activity, Bell, Languages, LayoutDashboard, LogOut, Moon, Plug, Settings, Sun } from "lucide-react";
import type { ReactNode } from "react";
import { cn } from "@/lib/utils";
import { routeHref, type Route } from "@/lib/router";
import type { TranslationKey } from "@/lib/i18n";
import type { User } from "@/lib/types";
import { useI18n } from "@/lib/use-i18n";
import { useTheme } from "next-themes";
import { Button } from "./ui/button";

const NAV: ReadonlyArray<{ route: Route; label: TranslationKey; icon: typeof Activity }> = [
  { route: { name: "overview" }, label: "nav.overview", icon: LayoutDashboard },
  { route: { name: "monitors" }, label: "nav.monitors", icon: Activity },
  { route: { name: "channels" }, label: "nav.channels", icon: Bell },
  { route: { name: "plugins" }, label: "nav.plugins", icon: Plug },
  { route: { name: "settings" }, label: "nav.settings", icon: Settings },
];

function isActive(current: Route, target: Route): boolean {
  if (current.name === "monitor") return target.name === "monitors";
  return current.name === target.name;
}

export function AppShell({
  route,
  user,
  onLogout,
  children,
}: {
  route: Route;
  user?: User;
  onLogout: () => void;
  children: ReactNode;
}) {
  const { t, language, setLanguage } = useI18n();
  const { resolvedTheme, setTheme } = useTheme();
  const dark = resolvedTheme === "dark";
  const toggle = () => setTheme(dark ? "light" : "dark");

  return (
    <div className="flex min-h-dvh flex-col lg:flex-row">
      <aside className="flex shrink-0 flex-col border-b border-border bg-card lg:w-52 lg:border-r lg:border-b-0">
        <div className="flex h-12 items-center gap-2 px-4">
          <span className="text-sm font-semibold tracking-tight">{t("app.name")}</span>
          <span className="rounded-sm bg-muted px-1.5 py-0.5 font-mono text-[10px] uppercase text-muted-foreground">
            {t("app.tagline")}
          </span>
        </div>
        <nav className="flex gap-1 overflow-x-auto px-2 pb-2 lg:flex-1 lg:flex-col lg:px-2 lg:pb-0">
          {NAV.map((item) => {
            const Icon = item.icon;
            const active = isActive(route, item.route);
            return (
              <a
                key={item.route.name}
                href={routeHref(item.route)}
                aria-current={active ? "page" : undefined}
                className={cn(
                  "flex items-center gap-2 rounded-md px-2.5 py-1.5 text-sm whitespace-nowrap transition-colors",
                  active ? "bg-accent font-medium text-foreground" : "text-muted-foreground hover:bg-accent/60 hover:text-foreground",
                )}
              >
                <Icon className="size-4 shrink-0" />
                {t(item.label)}
              </a>
            );
          })}
        </nav>
        <div className="hidden items-center justify-between gap-2 border-t border-border px-3 py-2 lg:flex">
          <span className="truncate text-xs text-muted-foreground">{user?.username}</span>
          <Button variant="ghost" size="icon" onClick={onLogout} aria-label={t("action.logout")} title={t("action.logout")}>
            <LogOut />
          </Button>
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-12 shrink-0 items-center justify-end gap-1 border-b border-border px-3 lg:px-6">
          <Button
            variant="ghost"
            size="sm"
            onClick={() => setLanguage(language === "zh" ? "en" : "zh")}
            aria-label={t("lang.toggle")}
            title={t("lang.toggle")}
          >
            <Languages />
            {language === "zh" ? "中文" : "EN"}
          </Button>
          <Button variant="ghost" size="icon" onClick={toggle} aria-label={t("theme.toggle")} title={t("theme.toggle")}>
            {dark ? <Sun /> : <Moon />}
          </Button>
          <Button variant="ghost" size="icon" className="lg:hidden" onClick={onLogout} aria-label={t("action.logout")}>
            <LogOut />
          </Button>
        </header>
        <main className="mx-auto w-full max-w-[1400px] flex-1 space-y-4 p-3 lg:p-6">{children}</main>
      </div>
    </div>
  );
}

import { Check, Languages } from "lucide-react";
import { detectLanguage, LANGUAGES } from "@/lib/i18n";
import { useI18n } from "@/lib/use-i18n";
import { cn } from "@/lib/utils";
import { Button } from "./ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "./ui/dropdown-menu";

// The language switcher, shared by the app shell and the login page (the
// login page previously had no way to correct a wrong detection before
// signing in). The first item is not a language: "auto" follows the browser,
// and its trailing name shows the language that currently resolves to, so
// picking it is never a blind choice. Checks follow the preference, not the
// resolved language — in auto mode exactly one item (auto itself) is marked.
export function LanguageMenu() {
  const { t, preference, setPreference } = useI18n();
  // The hint names what auto would resolve to right now — the browser
  // detection, not the language currently on screen. The two differ while a
  // concrete language is selected, and showing the current one there would
  // promise the wrong destination. Recomputed on every render, and the
  // provider re-renders on languagechange, so it tracks the browser too.
  const autoLanguage = detectLanguage(navigator.languages ?? [navigator.language]);
  const autoName = LANGUAGES.find((option) => option.code === autoLanguage)?.name ?? autoLanguage;

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={<Button variant="ghost" size="icon-sm" aria-label={t("lang.toggle")} title={t("lang.toggle")} />}
      >
        <Languages />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-auto min-w-44">
        <DropdownMenuItem className="whitespace-nowrap" onClick={() => setPreference("auto")}>
          <Check className={cn("size-4", preference !== "auto" && "opacity-0")} />
          {t("lang.auto")}
          <span className="text-xs text-muted-foreground">{autoName}</span>
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        {LANGUAGES.map((option) => (
          <DropdownMenuItem key={option.code} className="whitespace-nowrap" onClick={() => setPreference(option.code)}>
            <Check className={cn("size-4", preference !== option.code && "opacity-0")} />
            {option.name}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

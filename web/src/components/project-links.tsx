import { Bug, ExternalLink, GitFork, Tag } from "lucide-react";
import type { TranslationKey } from "@/lib/i18n";
import { useI18n } from "@/lib/use-i18n";
import { cn } from "@/lib/utils";

export const REPO_URL = "https://github.com/bangzi-dev/bangzi";
export const ISSUES_URL = "https://github.com/bangzi-dev/bangzi/issues";
export const RELEASES_URL = "https://github.com/bangzi-dev/bangzi/releases";

// Where the project lives: source, bug reports, releases. Shown on the
// sign-in card, in the sidebar footer and in Settings → About, so the way
// back to the project (and to somewhere to file a bug) is never more than a
// glance away. Links open in a new tab: leaving the console to file an issue
// should not throw away whatever was on screen.
const LINKS: Array<{ href: string; labelKey: TranslationKey; icon: typeof GitFork }> = [
  { href: REPO_URL, labelKey: "project.repo", icon: GitFork },
  { href: ISSUES_URL, labelKey: "project.issues", icon: Bug },
  { href: RELEASES_URL, labelKey: "project.releases", icon: Tag },
];

export function ProjectLinks({ className }: { className?: string }) {
  const { t } = useI18n();
  return (
    <span className={cn("inline-flex flex-wrap items-center gap-x-3.5 gap-y-1", className)}>
      {LINKS.map((link) => (
        <a
          key={link.href}
          href={link.href}
          target="_blank"
          rel="noreferrer"
          className="inline-flex items-center gap-1 text-[11px] text-muted-foreground underline-offset-2 transition-colors hover:text-foreground hover:underline"
        >
          <link.icon className="size-3" />
          {t(link.labelKey)}
          <ExternalLink className="size-2.5 opacity-60" />
        </a>
      ))}
    </span>
  );
}

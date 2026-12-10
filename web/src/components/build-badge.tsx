import { Check, Copy } from "lucide-react";
import { useState } from "react";
import { pullCommand } from "@/lib/build-info";
import { formatBuildDetail, formatBuildVersion } from "@/lib/format";
import { useI18n } from "@/lib/use-i18n";
import type { BuildInfo } from "@/lib/types";
import { cn } from "@/lib/utils";

/**
 * The running build, with its commit hash and build date one interaction away.
 *
 * `title` alone hides that detail from keyboard and touch users, so the label is
 * a real button: focusing it and pressing Enter, or tapping it, reveals the same
 * string a mouse hover would.
 *
 * When the operator opted into the update check and the server found a newer
 * release, the same panel says so, links the notes and offers the pull command.
 * It is a notice only: nothing here replaces the running binary.
 */
export function BuildBadge({ build, className }: { build?: BuildInfo | null; className?: string }) {
  const { t } = useI18n();
  const label = formatBuildVersion(build);
  const detail = formatBuildDetail(build);
  const update = build?.hasUpdate === true;
  const pull = update ? pullCommand(build?.latestTag) : "";
  const [open, setOpen] = useState(false);
  const [copied, setCopied] = useState(false);

  if (!label) return null;

  // A source build has neither a commit nor a date, and never reports an
  // update, so there is nothing to reveal and the label stays plain text.
  if (detail === label && !update) {
    return (
      <span className={cn("shrink-0 truncate px-1 text-[10px] leading-4 text-muted-foreground/80", className)}>
        {label}
      </span>
    );
  }

  const copy = async () => {
    if (!pull) return;
    try {
      await navigator.clipboard.writeText(pull);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      // A browser that refuses clipboard access still shows the command, which
      // is the part that matters; nothing here is worth an error toast.
    }
  };

  return (
    <span className={cn("relative inline-flex min-w-0", className)}>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((value) => !value)}
        onBlur={() => setOpen(false)}
        title={detail}
        className={cn(
          "flex shrink-0 items-center gap-1 truncate rounded px-1 text-[10px] leading-4 underline-offset-2 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none",
          update ? "text-warning" : "text-muted-foreground/80",
        )}
      >
        {update ? <span aria-hidden className="size-1.5 rounded-full bg-warning" /> : null}
        {label}
      </button>
      {open ? (
        <span
          role="status"
          className="absolute bottom-full left-0 z-50 mb-1 flex w-max max-w-[18rem] flex-col gap-1 rounded-md bg-popover px-2 py-1.5 text-[11px] text-popover-foreground ring-1 ring-border"
        >
          <span className="whitespace-nowrap">{detail}</span>
          {update ? (
            <>
              <span className="font-medium text-warning">{t("build.updateAvailable")}</span>
              {build?.updateURL ? (
                <a
                  href={build.updateURL}
                  target="_blank"
                  rel="noreferrer"
                  className="underline underline-offset-2 hover:text-foreground"
                >
                  {build.latestTag ?? build.latest} · {t("build.releaseNotes")}
                </a>
              ) : null}
              {pull ? (
                <span className="flex items-center gap-1.5">
                  <code className="truncate rounded bg-muted px-1 py-0.5 font-mono text-[10px]">{pull}</code>
                  <button
                    type="button"
                    onClick={() => void copy()}
                    aria-label={t("build.copyPull")}
                    title={t("build.copyPull")}
                    className="shrink-0 rounded p-0.5 text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                  >
                    {copied ? <Check className="size-3" /> : <Copy className="size-3" />}
                  </button>
                </span>
              ) : null}
              {copied ? <span className="text-muted-foreground">{t("build.copied")}</span> : null}
            </>
          ) : null}
        </span>
      ) : null}
    </span>
  );
}

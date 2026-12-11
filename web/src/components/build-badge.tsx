import { Check, Copy, ExternalLink } from "lucide-react";
import { pullCommand } from "@/lib/build-info";
import { EMPTY, formatBuildDetail, formatBuildVersion, formatDateTime } from "@/lib/format";
import { commitUrl, releaseUrl } from "@/components/project-links";
import { useI18n } from "@/lib/use-i18n";
import { useCopyText } from "@/lib/use-copy-text";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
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
  const { t, locale } = useI18n();
  const label = formatBuildVersion(build);
  const detail = formatBuildDetail(build);
  const update = build?.hasUpdate === true;
  const pull = update ? pullCommand(build?.latestTag) : "";
  const { copied, copy: copyText } = useCopyText(1500);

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

  // One labelled row per field instead of the single `detail` string: the
  // 40-character commit hash cannot wrap at the " · " separators, so as one
  // nowrap line it spilled straight out of the panel. Stacked rows plus
  // `break-all` keep every value inside the panel.
  //
  // A release's version links to its GitHub release and its commit to the
  // commit page, each only when the value can name one (see project-links).
  // The build time reads in the operator's locale; the raw RFC3339 string
  // stays on the `title` (hover) and in `detail`, where a bug report copy
  // needs the unambiguous form. An unparseable date shows as-is.
  const builtAt = build?.date ? formatDateTime(build.date, locale) : "";
  const rows: Array<{
    label: string;
    value: string;
    href?: string;
    title?: string;
    dateTime?: string;
    mono?: boolean;
  }> = [
    { label: t("build.version"), value: label, href: releaseUrl(build?.tag) || undefined, mono: true },
    ...(build?.commit
      ? [{ label: t("build.commit"), value: build.commit, href: commitUrl(build.commit) || undefined, mono: true }]
      : []),
    ...(build?.date
      ? [
          {
            label: t("build.builtAt"),
            value: builtAt === EMPTY ? build.date : builtAt,
            title: builtAt === EMPTY ? undefined : build.date,
            dateTime: build.date,
          },
        ]
      : []),
  ];

  return (
    <Popover>
      <PopoverTrigger
        title={detail}
        className={cn(
          "flex min-w-0 items-center gap-1 truncate rounded px-1 text-[10px] leading-4 underline-offset-2 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none",
          update ? "text-warning" : "text-muted-foreground/80",
          className,
        )}
      >
        {update ? <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-warning" /> : null}
        <span className="truncate">{label}</span>
      </PopoverTrigger>
      <PopoverContent
        side="top"
        align="start"
        sideOffset={6}
        // Content-sized, not a fixed width: `w-max` lets the panel be exactly
        // as wide as its widest row (a short SHA or a short localized date
        // makes a narrow panel), `min-w-44` keeps a sparse panel from
        // collapsing, and the `max-w` only caps it at the viewport (with
        // `break-all` wrapping whatever still does not fit).
        className="w-max min-w-44 max-w-[min(26rem,calc(100vw_-_2rem))] gap-3 p-3 text-[11px] leading-4"
      >
        <dl className="flex flex-col gap-2.5">
          {rows.map((row) => (
            <div key={row.label} className="flex min-w-0 flex-col gap-0.5">
              <dt className="text-[10px] leading-3 font-medium tracking-wide text-muted-foreground uppercase">
                {row.label}
              </dt>
              <dd className="min-w-0">
                {row.href ? (
                  <a
                    href={row.href}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex max-w-full min-w-0 items-start gap-1 underline-offset-2 hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                  >
                    <span className={cn("break-all select-all", row.mono && "font-mono")}>{row.value}</span>
                    <ExternalLink aria-hidden className="mt-px size-3 shrink-0 text-muted-foreground" />
                  </a>
                ) : row.dateTime ? (
                  <time dateTime={row.dateTime} title={row.title} className="break-all">
                    {row.value}
                  </time>
                ) : (
                  <span className={cn("break-all select-all", row.mono && "font-mono")}>{row.value}</span>
                )}
              </dd>
            </div>
          ))}
        </dl>
        {update ? (
          <div className="flex flex-col gap-1.5 border-t border-border pt-2.5">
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
                <code className="min-w-0 flex-1 truncate rounded bg-muted px-1 py-0.5 font-mono text-[10px]">
                  {pull}
                </code>
                <button
                  type="button"
                  onClick={() => pull && void copyText(pull, { silent: true })}
                  aria-label={t("build.copyPull")}
                  title={t("build.copyPull")}
                  className="shrink-0 rounded p-0.5 text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                >
                  {copied ? <Check className="size-3" /> : <Copy className="size-3" />}
                </button>
              </span>
            ) : null}
            {copied ? <span className="text-muted-foreground">{t("build.copied")}</span> : null}
          </div>
        ) : null}
      </PopoverContent>
    </Popover>
  );
}

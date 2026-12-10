import { renderMarkdown } from "@/lib/markdown";
import { useI18n } from "@/lib/use-i18n";
import { cn } from "@/lib/utils";

// Live preview of operator Markdown, rendered with the same subset the
// public status page supports. The renderer escapes everything first, so
// the HTML it produces is safe to inject (see lib/markdown).
export function MarkdownPreview({ source, className }: { source: string; className?: string }) {
  const { t } = useI18n();
  if (source.trim() === "") return null;
  return (
    <div
      className={cn(
        "rounded-xl px-3.5 py-2.5 ring-1 ring-border/60",
        "[&_h1]:mt-2 [&_h1]:text-base [&_h1]:font-semibold [&_h2]:mt-2 [&_h2]:text-sm [&_h2]:font-semibold",
        "[&_h3]:mt-2 [&_h3]:text-sm [&_h3]:font-semibold [&_h4]:mt-1.5 [&_h4]:font-semibold [&_h5]:mt-1.5 [&_h5]:font-semibold [&_h6]:mt-1.5 [&_h6]:font-semibold",
        "[&_p]:my-1 [&_ul]:my-1 [&_ul]:list-disc [&_ul]:pl-5 [&_ol]:my-1 [&_ol]:list-decimal [&_ol]:pl-5 [&_li]:my-0.5",
        "[&_blockquote]:border-l-2 [&_blockquote]:border-border [&_blockquote]:pl-2.5 [&_blockquote]:text-muted-foreground",
        "[&_code]:rounded [&_code]:bg-muted [&_code]:px-1 [&_code]:py-px [&_code]:font-mono [&_code]:text-xs",
        "[&_pre]:my-1.5 [&_pre]:overflow-x-auto [&_pre]:rounded-lg [&_pre]:bg-muted [&_pre]:p-2.5",
        "[&_pre_code]:bg-transparent [&_pre_code]:p-0",
        "[&_a]:text-primary [&_a]:underline [&_a]:underline-offset-2",
        "[&_table]:my-1.5 [&_table]:border-collapse [&_th]:border [&_th]:border-border [&_th]:px-1.5 [&_th]:py-0.5 [&_td]:border [&_td]:border-border [&_td]:px-1.5 [&_td]:py-0.5",
        "[&_hr]:my-2 [&_hr]:border-border",
        className,
      )}
    >
      <p className="mb-1 text-[11px] font-medium text-muted-foreground">{t("form.preview")}</p>
      <div className="text-sm" dangerouslySetInnerHTML={{ __html: renderMarkdown(source) }} />
    </div>
  );
}

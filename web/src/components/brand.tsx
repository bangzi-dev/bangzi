import { useId } from "react";
import { cn } from "@/lib/utils";
import markDarkRaw from "../../../assets/logo/bangzi-mark-dark.svg?raw";
import markRaw from "../../../assets/logo/bangzi-mark.svg?raw";

// The mark itself lives in assets/logo/ (bangzi-mark.svg + the lifted
// bangzi-mark-dark.svg for dark grounds); this component inlines those files
// instead of drawing the shape again. Inlining (rather than <img>) matters:
// iOS Safari rasterises an <img> SVG at the wrong size and it looks blurred
// at UI sizes, while an inline SVG is painted at the exact display size.
// The sidebar renders the lockup twice (desktop + mobile), so each inline
// copy gets its own gradient/mask ids.
export function BrandMark({ className }: { className?: string }) {
  const uid = useId().replace(/:/g, "");
  const light = uniqueIds(markRaw, uid);
  const dark = uniqueIds(markDarkRaw, uid, "d");
  return (
    <>
      <span
        aria-hidden
        className={cn("block size-8 shrink-0 dark:hidden [&>svg]:size-full", className)}
        dangerouslySetInnerHTML={{ __html: light }}
      />
      <span
        aria-hidden
        className={cn("hidden size-8 shrink-0 dark:block [&>svg]:size-full", className)}
        dangerouslySetInnerHTML={{ __html: dark }}
      />
    </>
  );
}

function uniqueIds(raw: string, uid: string, suffix = ""): string {
  return raw
    .split('id="g"')
    .join(`id="g-${suffix}${uid}"`)
    .split("url(#g)")
    .join(`url(#g-${suffix}${uid})`)
    .split('id="cut"')
    .join(`id="cut-${suffix}${uid}"`)
    .split("url(#cut)")
    .join(`url(#cut-${suffix}${uid})`);
}

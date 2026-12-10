import { Activity, Bell, Palette, Puzzle } from "lucide-react";
import { useState } from "react";
import { cn } from "@/lib/utils";

// Tints come from the status palette so both themes stay in step.
const KINDS: Record<string, { icon: typeof Bell; tone: string }> = {
  notifier: { icon: Bell, tone: "bg-brand-soft text-brand-ink" },
  check: { icon: Activity, tone: "bg-up-soft text-up" },
  theme: { icon: Palette, tone: "bg-muted text-muted-foreground" },
};
const UNKNOWN = { icon: Puzzle, tone: "bg-muted text-muted-foreground" };

const SIZES = {
  // For inside select triggers and items, where a full tile would crowd the row.
  xs: { tile: "size-5", glyph: "size-3" },
  sm: { tile: "size-7", glyph: "size-3.5" },
  md: { tile: "size-9", glyph: "size-4" },
  lg: { tile: "size-11", glyph: "size-5" },
} as const;

// The image sits over the kind glyph rather than replacing it, so a slow or
// missing icon leaves a legible tile instead of an empty circle.
export function PluginIcon({
  src,
  kind,
  size = "md",
  className,
}: {
  src?: string;
  kind: string;
  size?: keyof typeof SIZES;
  className?: string;
}) {
  const [failedSrc, setFailedSrc] = useState<string | null>(null);
  const [shownSrc, setShownSrc] = useState<string | null>(null);
  const { icon: Icon, tone } = KINDS[kind] ?? UNKNOWN;
  const { tile, glyph } = SIZES[size];
  const imageSrc = src && src !== failedSrc ? src : null;
  const shown = imageSrc !== null && shownSrc === imageSrc;

  // Theme logos are wordmarks, and a wordmark in a small tile is an unreadable
  // sliver, so anything wider than it is tall keeps the kind glyph.
  const measure = (node: HTMLImageElement | null) => {
    if (!node || !imageSrc || node.naturalHeight === 0) return;
    setShownSrc(node.naturalWidth > node.naturalHeight * 1.5 ? null : imageSrc);
  };

  return (
    <span
      className={cn(
        // A soft rounded tile, so a plugin mark and the product's own mark
        // read as one family.
        "relative flex shrink-0 items-center justify-center overflow-hidden rounded-[29%] ring-1 ring-border/60 transition-colors duration-200",
        tile,
        // Brand marks assume a light ground, and the console has a dark theme, so
        // the tint only shows before the image arrives or when there is none.
        shown ? "bg-white" : tone,
        className,
      )}
    >
      <Icon className={cn(glyph, "transition-opacity duration-200", shown && "opacity-0")} />
      {imageSrc ? (
        <img
          src={imageSrc}
          alt=""
          referrerPolicy="no-referrer"
          draggable={false}
          // An image served from the cache can finish before React attaches its
          // listener, and then load never fires.
          ref={(node) => {
            if (node?.complete) measure(node);
          }}
          onLoad={(event) => measure(event.currentTarget)}
          onError={() => setFailedSrc(imageSrc)}
          className={cn(
            "absolute inset-0 size-full object-contain transition-opacity duration-200",
            shown ? "opacity-100" : "opacity-0",
          )}
        />
      ) : null}
    </span>
  );
}

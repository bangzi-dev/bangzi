import * as React from "react";
import * as RechartsPrimitive from "recharts";
import type { TooltipPayloadEntry, TooltipValueType } from "recharts";
import { cn } from "@/lib/utils";

const THEMES = { light: "", dark: ".dark" } as const;

export type ChartConfig = {
  [key: string]: {
    label?: React.ReactNode;
    icon?: React.ComponentType<{ className?: string }>;
  } & ({ color?: string; theme?: never } | { color?: never; theme: Record<keyof typeof THEMES, string> });
};

type ChartContextValue = { config: ChartConfig };

const ChartContext = React.createContext<ChartContextValue | null>(null);

function useChart(): ChartContextValue {
  const context = React.useContext(ChartContext);
  if (!context) throw new Error("Chart components must be used inside ChartContainer");
  return context;
}

function ChartStyle({ id, config }: { id: string; config: ChartConfig }) {
  const entries = Object.entries(config).filter(([, item]) => item.theme ?? item.color);
  if (entries.length === 0) return null;
  const css = entries
    .map(([key, item]) => {
      const colors = item.theme ?? { light: item.color, dark: item.color };
      const declarations = Object.entries(colors)
        .map(([theme, value]) => `${THEMES[theme as keyof typeof THEMES]}--color-${key}: ${value};`)
        .join("\n");
      return `[data-chart="${id}"] {\n${declarations}\n}`;
    })
    .join("\n");
  // Rendered as a text node, so the CSS is escaped by React rather than injected as raw HTML.
  return <style>{css}</style>;
}

export function ChartContainer({
  id,
  className,
  children,
  config,
  ...props
}: React.ComponentProps<"div"> & { config: ChartConfig; children: React.ReactElement }) {
  const generatedId = React.useId();
  const chartId = `chart-${id ?? generatedId.replace(/:/g, "")}`;
  return (
    <ChartContext.Provider value={{ config }}>
      <div
        data-chart={chartId}
        className={cn(
          "flex aspect-auto h-full w-full justify-center text-xs",
          "[&_.recharts-cartesian-axis-tick_text]:fill-muted-foreground [&_.recharts-cartesian-grid_line]:stroke-border",
          "[&_.recharts-surface]:outline-none",
          className,
        )}
        {...props}
      >
        <ChartStyle id={chartId} config={config} />
        <RechartsPrimitive.ResponsiveContainer width="100%" height="100%">
          {children}
        </RechartsPrimitive.ResponsiveContainer>
      </div>
    </ChartContext.Provider>
  );
}

export const ChartTooltip = RechartsPrimitive.Tooltip;

type ChartTooltipContentProps = React.ComponentProps<"div"> & {
  active?: boolean;
  payload?: ReadonlyArray<TooltipPayloadEntry>;
  label?: React.ReactNode;
  hideLabel?: boolean;
  labelFormatter?: (label: React.ReactNode) => React.ReactNode;
  valueFormatter?: (value: TooltipValueType | undefined, item: TooltipPayloadEntry) => React.ReactNode;
};

export function ChartTooltipContent({
  active,
  payload,
  label,
  hideLabel = false,
  labelFormatter,
  valueFormatter,
  className,
  ...props
}: ChartTooltipContentProps) {
  const { config } = useChart();
  if (!active || !payload || payload.length === 0) return null;
  const heading = labelFormatter ? labelFormatter(label) : label;
  return (
    <div
      className={cn(
        "min-w-40 rounded-md border border-border bg-card px-2.5 py-2 text-xs text-card-foreground shadow-md",
        className,
      )}
      {...props}
    >
      {!hideLabel && heading !== undefined ? (
        <div className="mb-1 font-medium text-muted-foreground">{heading}</div>
      ) : null}
      <div className="grid gap-1">
        {payload.map((item, index) => {
          const key = String(item.dataKey ?? item.name ?? index);
          const itemConfig = config[key];
          return (
            <div key={key} className="flex items-center justify-between gap-4">
              <span className="flex items-center gap-1.5 text-muted-foreground">
                <span
                  className="size-2 shrink-0 rounded-[2px]"
                  style={{ backgroundColor: item.color ?? `var(--color-${key})` }}
                />
                {itemConfig?.label ?? item.name ?? key}
              </span>
              <span className="num font-medium text-foreground">
                {valueFormatter ? valueFormatter(item.value, item) : String(item.value ?? "")}
              </span>
            </div>
          );
        })}
      </div>
    </div>
  );
}

import type * as React from "react";
import { Card } from "@/components/ui/card";
import { cn } from "@/lib/utils";

// One surface recipe for the whole console: soft radius, hairline ring and a
// shadow that is only visible where a panel sits on the canvas.
export function Panel({ className, ...props }: React.ComponentProps<typeof Card>) {
  return (
    <Card
      className={cn("panel-shadow rounded-2xl ring-border/60 [--card-spacing:--spacing(5)]", className)}
      {...props}
    />
  );
}

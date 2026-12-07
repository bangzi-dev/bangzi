// Row actions stay quiet until the pointer reaches them; deletion is the only
// one that turns red, so the destructive affordance reads the same everywhere.
export const ROW_ACTION = "text-muted-foreground hover:text-foreground";
export const DANGER_ACTION = "text-muted-foreground hover:text-down";
// Page-level destructive buttons already carry a border, so they only need the colour.
export const DANGER_TEXT = "text-down hover:text-down";

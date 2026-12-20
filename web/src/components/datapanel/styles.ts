/** Classes shared by the parts of the tab "Data". */
export const label = "text-2xs font-semibold tracking-[.06em] text-muted-foreground uppercase";
export const smallButton =
  "inline-flex h-5.5 cursor-pointer items-center gap-1 rounded-md border border-input bg-background px-1.75 text-2xs font-medium whitespace-nowrap text-foreground hover:bg-muted disabled:cursor-default disabled:opacity-50";
export const iconButton = "inline-grid size-6 cursor-pointer place-items-center rounded-md border border-input bg-background text-foreground disabled:opacity-40";
export const segment =
  "cursor-pointer rounded-sm border-0 bg-transparent px-1.75 py-px text-2xs whitespace-nowrap text-muted-foreground aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-sm";
export const copy = (text: string) => void navigator.clipboard?.writeText(text);

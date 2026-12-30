import type { ReactNode } from "react";
import type { Panels } from "../panels";
import { keyHint, type ShortcutId } from "../shortcuts";
import { LayoutBottomIcon, LayoutPropertiesIcon, LayoutSidebarIcon, MaximizeIcon } from "./Icons";
import { IconButton } from "./ui/Button";

/** The keys of a shortcut for aria-keyshortcuts, e.g. "Control+Shift+B". */
const ariaKeys = (id: ShortcutId) => keyHint(id, false).replace("Ctrl", "Control");

function Switch(props: { label: string; title: string; id: ShortcutId; pressed: boolean; disabled?: boolean; accent?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <IconButton
      size={30}
      label={props.label}
      tooltip={props.title}
      keys={props.disabled ? undefined : keyHint(props.id)}
      aria-keyshortcuts={ariaKeys(props.id)}
      pressed={props.pressed}
      quiet={!props.accent}
      blocked={props.disabled}
      onClick={props.onClick}
      className={"group" + (props.pressed && !props.accent ? " text-foreground!" : "")}
    >
      {props.children}
    </IconButton>
  );
}

/**
 * The switches of the layout in the header (mockup E30): sidebar (Ctrl+B), panel below the canvas
 * (Ctrl+J) and properties (Ctrl+Shift+B), in the style of VS Code, and "Maximize canvas"
 * (Ctrl+Shift+Enter). Without an open file, panel below and properties are greyed out; the
 * properties belong to the canvas.
 */
export function LayoutSwitches(props: { panels: Panels; active: string | null }) {
  const { panels } = props;
  // What the file shown now reported; other tabs (runs, images) have neither panel.
  const report = panels.report && panels.report.path === props.active ? panels.report : null;
  const bottom = !panels.maximized && !!report?.bottomOpen;
  const hint = (shown: boolean, what: string) => `${shown ? "Hide" : "Show"} ${what}`;
  return (
    <div role="group" aria-label="Layout" className="inline-flex items-center gap-0.5">
      <Switch label="Sidebar" title={hint(panels.sidebar, "sidebar")} id="toggleSidebar" pressed={panels.sidebar} onClick={panels.toggleSidebar}>
        <LayoutSidebarIcon width={18} height={18} />
      </Switch>
      <Switch
        label="Panel below the canvas"
        title={hint(bottom, "panel below the canvas")}
        id="toggleBottom"
        pressed={bottom}
        disabled={!report}
        onClick={panels.toggleBottom}
      >
        <LayoutBottomIcon width={18} height={18} />
      </Switch>
      <Switch
        label="Properties panel"
        title={report?.properties ? hint(panels.properties, "properties") : "The properties panel belongs to the canvas"}
        id="toggleProperties"
        pressed={panels.properties && !!report?.properties}
        disabled={!report?.properties}
        onClick={panels.toggleProperties}
      >
        <LayoutPropertiesIcon width={18} height={18} />
      </Switch>
      <span className="mx-1 h-4.5 w-px bg-border" />
      <Switch
        label="Maximize canvas"
        title={panels.maximized ? "Restore panels" : "Maximize canvas"}
        id="maximize"
        pressed={panels.maximized}
        accent
        onClick={panels.toggleMaximize}
      >
        <MaximizeIcon width={18} height={18} />
      </Switch>
    </div>
  );
}

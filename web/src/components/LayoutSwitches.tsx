import type { ReactNode } from "react";
import type { Panels } from "../panels";
import { keyHint, type ShortcutId } from "../shortcuts";
import { LayoutBottomIcon, LayoutPropertiesIcon, LayoutSidebarIcon, MaximizeIcon } from "./Icons";

/** The keys of a shortcut for aria-keyshortcuts, e.g. "Control+Shift+B". */
const ariaKeys = (id: ShortcutId) => keyHint(id, false).replace("Ctrl", "Control");

function Switch(props: { label: string; title: string; id: ShortcutId; pressed: boolean; disabled?: boolean; accent?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-label={props.label}
      title={props.title}
      aria-keyshortcuts={ariaKeys(props.id)}
      aria-pressed={props.pressed}
      disabled={props.disabled}
      onClick={props.onClick}
      className={
        "group inline-grid size-7 cursor-pointer place-items-center rounded-md border border-transparent bg-transparent p-0 text-muted-foreground hover:bg-accent hover:text-accent-foreground aria-pressed:text-foreground disabled:cursor-default disabled:opacity-45 disabled:hover:bg-transparent disabled:hover:text-muted-foreground" +
        (props.accent ? " aria-pressed:bg-accent aria-pressed:text-accent-foreground" : "")
      }
    >
      {props.children}
    </button>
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
  const hint = (shown: boolean, what: string, id: ShortcutId) => `${shown ? "Hide" : "Show"} ${what} (${keyHint(id)})`;
  return (
    <div role="group" aria-label="Layout" className="inline-flex items-center gap-0.5">
      <Switch label="Sidebar" title={hint(panels.sidebar, "sidebar", "toggleSidebar")} id="toggleSidebar" pressed={panels.sidebar} onClick={panels.toggleSidebar}>
        <LayoutSidebarIcon width={18} height={18} />
      </Switch>
      <Switch
        label="Panel below the canvas"
        title={hint(bottom, "panel below the canvas", "toggleBottom")}
        id="toggleBottom"
        pressed={bottom}
        disabled={!report}
        onClick={panels.toggleBottom}
      >
        <LayoutBottomIcon width={18} height={18} />
      </Switch>
      <Switch
        label="Properties panel"
        title={report?.properties ? hint(panels.properties, "properties", "toggleProperties") : "The properties panel belongs to the canvas"}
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
        title={`${panels.maximized ? "Restore panels" : "Maximize canvas"} (${keyHint("maximize")})`}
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

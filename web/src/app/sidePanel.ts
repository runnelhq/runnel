import { kindOf } from "../files";
import type { PaletteTarget } from "../components/Palette";
import type { ReferenceTarget } from "../components/ReferencePanel";

/** The lower part of the sidebar (mockup E18) and what it shows. */
export interface SidePanel {
  /** pending: the active tab is not known yet (the remembered tabs are not back). */
  panel: "pending" | "palette" | "reference" | null;
  /** The target of the palette; null shows the hint to open a workflow or pipeline. */
  palette: PaletteTarget | null;
  /** The target of the reference; null while the file loads (the panel keeps its place). */
  reference: ReferenceTarget | null;
}

/** Files with the reference below the explorer (useReference in fileview). */
const referenceKinds = new Set(["project", "environment", "trigger", "connection", "test"]);

/**
 * sidePanelOf chooses the lower part of the sidebar from the path of the active tab (E36):
 * the palette for workflows, pipelines and composite actions, the reference for project.yaml,
 * environments, triggers, connections and tests. The path is known before the file has
 * loaded, so the panel does not leave and come back while it loads; until the file reports
 * its target, the palette shows the types of its kind (not editable yet) and the reference
 * keeps its place. Before the remembered tabs are back (active undefined), the panel waits
 * instead of showing the palette of no file. Targets the file reported for another path (the tab before) are not used.
 */
export function sidePanelOf(active: string | null | undefined, onRuns: boolean, palette: PaletteTarget | null, reference: ReferenceTarget | null): SidePanel {
  if (active === undefined && !onRuns) return { panel: "pending", palette: null, reference: null };
  if (!active || onRuns) return { panel: "palette", palette: null, reference: null };
  const kind = kindOf(active);
  if (kind === "workflow" || kind === "pipeline" || kind === "action") {
    const own: PaletteTarget = palette?.path === active ? palette : { path: active, kind: kind === "pipeline" ? "pipeline" : "workflow", editable: false, hasStart: false };
    return { panel: "palette", palette: own, reference: null };
  }
  if (referenceKinds.has(kind)) return { panel: "reference", palette: null, reference: reference?.path === active ? reference : null };
  return { panel: null, palette: null, reference: null };
}

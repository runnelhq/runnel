import { useEffect, useState } from "react";
import { apiBase } from "./api";
import { blockFile } from "./files";

/** A JSON Schema as generated from a configuration struct (ADR 0014); only what the editor needs. */
export interface Schema {
  type?: string;
  description?: string;
  format?: string;
  enum?: unknown[];
  default?: unknown;
  examples?: unknown[];
  properties?: Record<string, Schema>;
  required?: string[];
  items?: Schema;
  /** The property applies only when a sibling has one of these values (x-runnel-only, E14). */
  "x-runnel-only"?: Record<string, unknown[]>;
  /** The connection types a field of format runnel-connection accepts (ADR 0022). */
  "x-runnel-connection"?: string[];
  /** The schema of this mapping by the value of the sibling field type, e.g. with: of a connection. */
  "x-runnel-variants"?: Record<string, Schema>;
  /** The section of a form the field belongs to (x-runnel-group, S39c2a). */
  "x-runnel-group"?: string;
  /** The field is renamed or deprecated (ADR 0029); x-runnel-replacement tells what to write instead. */
  deprecated?: boolean;
  "x-runnel-replacement"?: string;
}

/** Descriptor of an action or transform type (GET /catalog, ADR 0014). */
export interface Descriptor {
  type: string;
  category: string;
  label: string;
  description: string;
  schema?: Schema;
  /** Transforms: can pass records to an error link. */
  recordErrors?: boolean;
  /** Transforms: can run in several copies. */
  parallel?: boolean;
  /** A short configuration ("with:" in YAML) for the help in the panel (E14b); missing without configuration. */
  example?: string;
  /** Input transforms: can propose their fields ("Detect fields", S46). */
  detectFields?: boolean;
  /** Transforms: take lookup data over an info link (S23b), e.g. core.stream-lookup. */
  infoInput?: boolean;
  /** The plugin the type comes from; missing for built-in types. */
  plugin?: string;
  /** A composite action only composite actions may use (internal: true, ADR 0034): not in the palette. */
  internal?: boolean;
  /** The file of a composite action of a plugin, relative to the project, e.g. plugins/msgraph/actions/upload.action.yaml (S129c). */
  file?: string;
  /** Actions: the parts of result.output; transforms: the fields set, "<…>" for names from the configuration (E15b). */
  outputs?: OutputField[];
  /** Transforms: which records it passes on and over which links (E15b). */
  records?: string;
  /** When the type fails and, for transforms, which records go to the error link (E15b). */
  errors?: string;
  /** Limits of size, number and time, with their defaults (E15b). */
  limits?: string[];
}

/** A connection type of the catalog (E15e): its fields, what Test connection checks, errors and an example. */
export interface ConnectionType {
  type: string;
  label: string;
  /** The group of a built-in type: "database" or "network"; missing for plugins. */
  category?: string;
  /** The sign in the editor (ConnectionIcon): database, database-file, folder, globe, mail or server; missing for plugins. */
  icon?: string;
  /** Where New → Connection lists a built-in type (E49): "files", "databases" or "web"; missing for plugins. */
  group?: string;
  /** A few words beside the label in New → Connection; missing: none. */
  note?: string;
  description: string;
  schema?: Schema;
  /** A complete connection file in YAML; missing for plugins. */
  example?: string;
  /** When connecting and signing in fail; missing for plugins. */
  errors?: string;
  /** What Test connection checks; missing without a test. */
  test?: string;
  /** The plugin the type comes from; missing for built-in types. */
  plugin?: string;
}

/** The colour of the tile of a connection type (S39b): by its category from the catalog, general for plugins. */
export function connectionColor(category?: string, plugin?: string): string {
  if (plugin) return categoryColor.general;
  return category === "network" ? categoryColor.network : categoryColor.database;
}

/** A part of the output of an action or a field set by a transform (E15b). */
export interface OutputField {
  name: string;
  type: string;
  description: string;
}

/** Category colours of the tiles (design/README.md, chapter 3.3); transforms: KONZEPT 12.2. */
export const categoryColor: Record<string, string> = {
  general: "var(--rn-kategorie-allgemein)",
  execution: "var(--rn-kategorie-ausfuehrung)",
  files: "var(--rn-kategorie-dateien)",
  network: "var(--rn-kategorie-netzwerk)",
  database: "var(--rn-kategorie-datenbank)",
  input: "var(--rn-kategorie-eingabe)",
  transform: "var(--rn-kategorie-transformation)",
  flow: "var(--rn-kategorie-fluss)",
  combine: "var(--rn-kategorie-transformation)",
  output: "var(--rn-kategorie-ausgabe)",
};

/** Names of the action categories in the palette, in this order (ADR 0014). */
export const categoryLabel: Record<string, string> = {
  general: "General",
  execution: "Execution",
  files: "Files",
  network: "Network",
  database: "Database",
};

/** Names of the transform categories in the palette, in this order (KONZEPT 12.2). */
export const transformCategoryLabel: Record<string, string> = {
  input: "Input",
  transform: "Transform",
  flow: "Flow",
  execution: "Execution",
  combine: "Combine",
  output: "Output",
};

/**
 * The group of a type in the palette: its category; a type of a plugin without one of the
 * categories (empty category) gets a group of its plugin, "plugin:<name>", a composite
 * action of the project (project.<name>, ADR 0034) the group "project".
 */
export const paletteGroup = (d: Descriptor) =>
  d.category || (d.plugin ? `plugin:${d.plugin}` : d.type.startsWith("project.") ? "project" : "general");

/** Name of a group of the palette: that of the category, "Plugin: <name>" for a plugin, "Project" for composite actions of the project. */
export const groupLabel = (group: string, labels: Record<string, string>) =>
  labels[group] ?? (group.startsWith("plugin:") ? `Plugin: ${group.slice("plugin:".length)}` : group === "project" ? "Project" : group);

/**
 * A composite action (ADR 0034): a building block made of other actions, of the project
 * (project.<name>) or of a plugin (with the file of its definition in the catalog, S129c).
 */
export const isComposite = (type: string) => (type.startsWith("project.") && type.length > "project.".length) || !!loaded?.workflow.get(type)?.file;

/** The source of a composite action, shown beside it (mockup E44a): "Project" or the name of its plugin. */
export const compositeSource = (d: Descriptor) => d.plugin ?? "Project";

/**
 * The file that defines a composite action: <name>.action.yaml in the project, found by its
 * name (ADR 0032), or the file in the folder of its plugin as the catalog names it (S129c).
 */
export const compositeFile = (type: string, files?: Iterable<string>) =>
  loaded?.workflow.get(type)?.file ?? blockFile("action", type.slice("project.".length), files);

/** Colour of the tile of a type; general for an unknown category. */
export const tileColor = (d: Descriptor) => categoryColor[d.category] ?? categoryColor.general;

/**
 * The action type being dragged from the palette. During a drag, the browser does not
 * reveal the dragged data to the drop target, but the canvas needs the type to show
 * the preview card.
 */
export const paletteDrag: { type: string | null } = { type: null };

/** Data type of a palette entry in a drag-and-drop transfer. */
export const paletteMime = "application/x-runnel-action";

/** Actions and transforms have separate namespaces (ADR 0013). */
export type CatalogKind = "workflow" | "pipeline";
type Catalogs = Record<CatalogKind, Map<string, Descriptor>> & { connection: Map<string, ConnectionType> };

let cache: Promise<Catalogs> | null = null;
// The catalog last loaded, for what only needs a type (isComposite, compositeFile).
let loaded: Catalogs | null = null;

function load(): Promise<Catalogs> {
  cache ??= fetch(`${apiBase}/catalog`)
    .then((r) =>
      r.ok ? (r.json() as Promise<{ actions?: Descriptor[]; transforms?: Descriptor[]; connectionTypes?: ConnectionType[] }>) : Promise.reject(new Error(r.statusText)),
    )
    .then((c) => {
      loaded = {
        workflow: new Map((c.actions ?? []).map((d) => [d.type, d])),
        pipeline: new Map((c.transforms ?? []).map((d) => [d.type, d])),
        connection: new Map((c.connectionTypes ?? []).map((d) => [d.type, d])),
      };
      return loaded;
    })
    .catch((err: unknown) => {
      cache = null; // retry on the next use
      throw err;
    });
  return cache;
}

const none = new Map<string, Descriptor>();

// The catalog changes with the plugins of the project (trusted, untrusted, updated): then
// it is loaded again and every user of it is told (S52, test of the first release).
const listeners = new Set<() => void>();
let version = 0;

/** Loads the catalog again, e.g. after a plugin was trusted; open files are checked again. */
export function refreshCatalog() {
  cache = null;
  version++;
  for (const l of listeners) l();
}

/** A number that changes whenever the catalog is loaded again (refreshCatalog). */
export function useCatalogVersion(): number {
  const [v, setV] = useState(version);
  useEffect(() => {
    const update = () => setV(version);
    listeners.add(update);
    return () => {
      listeners.delete(update);
    };
  }, []);
  return v;
}

/**
 * useCatalog returns the descriptors by type (empty until loaded): of the actions for a
 * workflow, of the transforms for a pipeline.
 */
export function useCatalog(kind: CatalogKind = "workflow"): Map<string, Descriptor> {
  return useCatalogs()?.[kind] ?? none;
}

const noConnections = new Map<string, ConnectionType>();

/** The connection types of the catalog by type (E15e), with those of trusted plugins; empty until loaded. */
export function useConnectionTypes(): Map<string, ConnectionType> {
  return useCatalogs()?.connection ?? noConnections;
}

function useCatalogs(): Catalogs | null {
  const [catalogs, setCatalogs] = useState<Catalogs | null>(null);
  const v = useCatalogVersion();
  useEffect(() => {
    let live = true;
    load().then(
      (c) => live && setCatalogs(c),
      () => live && setCatalogs(null),
    );
    return () => {
      live = false;
    };
  }, [v]);
  return catalogs;
}

import { blockName, isYAML, kindOf, type FileKind } from "../../files";
import { pluginOfFolder } from "../../plugins";
import { statusLook, type TestResult } from "../../tests";
import type { GraphKind, Workflow } from "../../workflow";
import type { View } from "./types";

/** What a file is and how its view shows it: as canvas, form, overview, document or text. */
export interface FileTraits {
  fileKind: FileKind;
  /** A composite action (ADR 0034, E44b2b1): a workflow inside, with its head in the properties panel; it does not run on its own. */
  isAction: boolean;
  /** The plugin whose folder holds this composite action (S129c), or null. */
  blockPlugin: string | null;
  /** A composite action of a plugin opens read only: a change would take the approval of the plugin back. */
  readOnly: boolean;
  /** Workflows, pipelines and composite actions are graphs: shown on the canvas and edited there. */
  graphKind: GraphKind | null;
  isGraph: boolean;
  isDoc: boolean;
  isPlugin: boolean;
  isTest: boolean;
  isConnection: boolean;
  isTrigger: boolean;
  settingsKind: "environment" | "project" | null;
  /** Files edited as text in the YAML view (E9, E10): graphs and the other files of a project. */
  editsText: boolean;
  /** Connections, triggers, environments and project.yaml open as a form (mockups S39b, E20), a plugin as its overview (S52b1). */
  isForm: boolean;
  /** The view has a "canvas" besides the text: the graph, a form, the overview, the preview of a document (E17) or a test. */
  hasCanvas: boolean;
}

/** The traits of the file at path; files are the files of the project (for the folders of plugins). */
export function fileTraits(path: string, files: Iterable<string>): FileTraits {
  const fileKind = kindOf(path);
  const isAction = fileKind === "action";
  const blockPlugin = isAction ? pluginOfFolder(path, files) : null;
  const graphKind: GraphKind | null = fileKind === "workflow" || fileKind === "pipeline" ? fileKind : isAction ? "workflow" : null;
  const isGraph = graphKind !== null;
  const isDoc = fileKind === "document";
  const isPlugin = fileKind === "plugin";
  const isTest = fileKind === "test";
  const isConnection = fileKind === "connection";
  const isTrigger = fileKind === "trigger";
  const settingsKind = fileKind === "environment" || fileKind === "project" ? fileKind : null;
  const isForm = isConnection || isTrigger || settingsKind !== null || isPlugin;
  return {
    fileKind,
    isAction,
    blockPlugin,
    readOnly: blockPlugin !== null,
    graphKind,
    isGraph,
    isDoc,
    isPlugin,
    isTest,
    isConnection,
    isTrigger,
    settingsKind,
    editsText: isGraph || isDoc || isForm || isTest,
    isForm,
    hasCanvas: isGraph || isDoc || isForm || isTest,
  };
}

/** The type of a composite action: project.<name>, or <namespace>.<name> in the folder of a plugin (the plugin's name until its namespace is known). */
export function actionTypeOf(path: string, plugin: string | null, namespace?: string): string {
  return `${plugin ? (namespace ?? plugin) : "project"}.${blockName(path)}`;
}

/** The type of a connection file from its text, for F1 in its form and the tooltip of Test connection (mockup E15f). */
export function connectionTypeOf(text = ""): string {
  return /^type:[ \t]*["']?([\w.-]+)/m.exec(text)?.[1] ?? "";
}

/** Summary of the shown file for the status bar, e.g. "YAML · UTF-8 · 40 lines". */
export function fileSummary(path: string, text: string, encoding: string): string {
  const lines = text.replace(/\r\n?/g, "\n").replace(/\n$/, "").split("\n").length;
  return [isYAML(path) ? "YAML" : /\.md$/i.test(path) ? "Markdown" : "Text", encoding, `${lines} ${lines === 1 ? "line" : "lines"}`].join(" · ");
}

/** The text of the status bar: the result of a test, the size of a graph or the summary of the text (with the cursor). */
export function statusText(s: {
  path: string;
  doc: { text: string; encoding: string };
  view: View;
  traits: Pick<FileTraits, "isAction" | "isTest" | "editsText">;
  graph?: Workflow;
  test?: TestResult | null;
  cursor?: string | null;
}): string {
  const { view, graph, test } = s;
  if (view === "canvas" && s.traits.isTest && test?.target) {
    return `Test · ${test.target.kind} ${test.target.name} · ${statusLook[test.status].symbol} ${test.status}`;
  }
  if (view === "canvas" && graph) {
    const kind = graph.kind === "pipeline" ? "Pipeline" : s.traits.isAction ? "Composite action" : "Workflow";
    const steps = graph.kind === "pipeline" ? "transforms" : "actions";
    return `${kind} · ${graph.actions?.length ?? 0} ${steps} · ${graph.links?.length ?? 0} links`;
  }
  return fileSummary(s.path, s.doc.text, s.doc.encoding) + (view === "yaml" && s.traits.editsText && s.cursor ? ` · ${s.cursor}` : "");
}

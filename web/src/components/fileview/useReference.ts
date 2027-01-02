import { useEffect, useMemo, useRef, type RefObject } from "react";
import { blocksOf, useProjectFiles } from "../../files";
import { useCatalog } from "../../catalog";
import type { FileKind } from "../../files";
import { insertField, useSchema, type Inserted } from "../../reference";
import type { GraphKind } from "../../workflow";
import type { AssistContext } from "../../yamlAssist";
import type { ReferenceAction, ReferenceTarget } from "../ReferencePanel";
import type { RunEdit } from "../../forms";
import type { Doc } from "./types";

/**
 * The reference (E18b): which file it helps with, and its requests to this file (go to a line, insert a
 * field or a variable); and the suggestions and hover in the YAML editor (E19): the schema of the file kind or the catalog.
 */
export function useReference(opts: {
  path: string;
  active: boolean;
  fileKind: FileKind;
  graphKind: GraphKind | null;
  doc: Doc | null;
  docRef: RefObject<Doc | null>;
  environments: string[] | undefined;
  onReference?: (target: ReferenceTarget | null) => void;
  request?: { seq: number; action: ReferenceAction } | null;
  flushTyping: RefObject<(() => void) | null>;
  runEdit: RunEdit;
  showInYAML: (line: number, from?: number, to?: number) => void;
}): AssistContext {
  const { path, active, fileKind, graphKind, doc, docRef, environments, onReference, request, flushTyping, runEdit, showInYAML } = opts;
  const refKind =
    fileKind === "project" || fileKind === "environment" || fileKind === "trigger" || fileKind === "connection" || fileKind === "test" ? fileKind : null;
  const refSchema = useSchema(refKind);
  const catalog = useCatalog(graphKind ?? "workflow");
  // Workflows and pipelines are named by name (ADR 0032): offered for workflow:, pipeline: and onError:.
  const files = useProjectFiles();
  const workflows = useMemo(() => blocksOf(files, "workflow").map((b) => b.name), [files]);
  const pipelines = useMemo(() => blocksOf(files, "pipeline").map((b) => b.name), [files]);
  const assist = useMemo<AssistContext>(
    () => ({
      schema: refKind ? refSchema : null,
      catalog: graphKind ? catalog : new Map(),
      steps: graphKind ? (graphKind === "pipeline" ? "transforms" : "actions") : undefined,
      environments: environments ?? [],
      trigger: refKind === "trigger",
      workflows,
      pipelines,
    }),
    [refKind, refSchema, graphKind, catalog, environments, workflows, pipelines],
  );
  useEffect(() => {
    if (active) onReference?.(refKind && doc ? { path, kind: refKind, text: doc.text } : null);
  }, [active, refKind, doc, path, onReference]);
  const done = useRef(0);
  useEffect(() => {
    const req = request;
    if (!req || req.seq === done.current || !docRef.current) return;
    done.current = req.seq;
    const a = req.action;
    if (a.op === "goto") return showInYAML(a.line, a.from, a.to);
    flushTyping.current?.();
    const [parent, key, schema] = a.op === "insert" ? [a.parent, a.key, a.schema] : ["variables", a.name, { type: "string" }];
    let ins: Inserted | undefined;
    void runEdit(async (text) => (ins = await insertField(path, text, parent, key, schema)).content).then(() => {
      if (ins) showInYAML(ins.line, ins.from, ins.to);
    });
  }, [request, doc, docRef, path, flushTyping, runEdit, showInYAML]);
  return assist;
}

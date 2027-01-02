import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { blocksOf } from "../files";
import { useReloads } from "../load";
import { graphOf, type Workflow } from "../workflow";
import type { Selection } from "./Canvas";
import type { BottomTab } from "./BottomPanel";
import type { TestResult } from "./ConnectionForm";
import { preloadFields } from "./lazy";
import { MatchFlash } from "./SearchPanel";
import { WaitingInputs, type OnErrorChoices } from "./properties/types";
import { compositeFile } from "../catalog";
import { useTestFile } from "./fileview/useTestFile";
import { runTarget } from "./fileview/FileBar";
import { FileNotice } from "./fileview/notices";
import { useToast } from "./fileview/ToastMessage";
import { noFiles } from "./fileview/types";
import { useCanvasEdits } from "./fileview/useCanvasEdits";
import { useNotes } from "./fileview/useNotes";
import { useDocument, useValidation } from "./fileview/useDocument";
import { useFileRun } from "./fileview/useFileRun";
import { useCallView } from "./fileview/useCallView";
import { openCall } from "../calls";
import type { CallRef } from "../stepdata";
import { usePluginFile } from "./fileview/usePluginFile";
import { usePreview } from "./fileview/usePreview";
import { useReference } from "./fileview/useReference";
import { useHelp, useShortcuts } from "./fileview/useShortcuts";
import { useFilePanels, useProperties } from "./fileview/useFilePanels";
import { useViews } from "./fileview/useViews";
import { actionTypeOf, connectionTypeOf, fileTraits, statusText } from "./fileview/fileKind";
import type { FileViewParts, FileViewProps } from "./fileview/parts";
import { FileBottom, FileHeader } from "./fileview/FileFrame";
import { FileContent } from "./fileview/FileContent";
import { FileSide } from "./fileview/FileSide";
import { FileViewDialogs } from "./fileview/FileViewDialogs";

/** A composite action does not run on its own ("Try…" comes with E44b3). */
const noRun = () => {};
/** The edits of a file that is read only change nothing (S129c). */
const refuseEdit = async () => null;

/**
 * Shows one file. Workflows and pipelines (S25a) open as canvas and can be edited there (E6a, E6b): every change
 * is applied to the text by the server; undo/redo keep text versions; saving uses the
 * ETag and asks what to do when the file was changed elsewhere. Other files are read-only.
 * The view stays mounted while its tab is open, so that unsaved changes survive tab switches.
 * The parts live in fileview/: the text and saving (useDocument), the edits of the canvas (useCanvasEdits),
 * running (useFileRun), the data preview (usePreview), canvas and YAML view (useViews), shortcuts and help
 * (useShortcuts), what a file is (fileKind). The hooks run here; the parts render from their state (FileViewParts):
 * the bar and notices above (FileHeader), the content (FileContent), the panels below (FileBottom) and on the
 * right (FileSide), the dialogs (FileViewDialogs).
 */
export function FileView(props: FileViewProps) {
  const { path, active, onSummary, onPalette, onDirty, onRegister, onRun } = props;
  const files = props.files ?? noFiles;
  const traits = useMemo(() => fileTraits(path, files), [path, files]);
  const { fileKind, isAction, blockPlugin, readOnly, graphKind, isGraph, isDoc, isTest, isTrigger, editsText, isConnection, isForm, hasCanvas } = traits;
  // The fields of the properties panel and the forms are loaded on demand; starting early,
  // they are usually there when they are shown.
  useEffect(() => {
    if (isGraph || isForm) preloadFields();
  }, [isGraph, isForm]);
  const [testResult, setTestResult] = useState<TestResult | null>(null);
  const [toast, setToast] = useToast();
  const [selection, setSelection] = useState<Selection>({ actions: [], links: [] });
  const [bottomTab, setBottomTab] = useState<BottomTab | null>(null);
  const [logFocus, setLogFocus] = useState<{ actionId: string; seq: number } | null>(null);
  // A field of the properties panel to show and focus, e.g. after clicking a problem.
  const [focusField, setFocusField] = useState<{ key: string; seq: number; expand?: boolean } | null>(null);
  // The actions and notes being saved as a building block (E45).
  const [extracting, setExtracting] = useState<FileViewParts["extracting"]>(null);
  // The transform whose fields are being detected (S46).
  const [detecting, setDetecting] = useState<string | null>(null);
  // The choices of settings.onError (S72b): the workflows of the project and that of project.yaml.
  const projectOnError = props.project?.onError;
  const onErrorChoices = useMemo<OnErrorChoices>(
    () => ({ workflows: blocksOf(files, "workflow"), project: projectOnError, self: path }),
    [files, projectOnError, path],
  );

  const file = useDocument(path, onDirty, onRegister);
  const { state, doc, docRef, doUndo, doRedo, save, setEditError, flushTyping } = file;
  const test = useTestFile({ path, isTest, save, reload: () => file.load(true), setEditError });
  const plugin = usePluginFile({ path, isPlugin: traits.isPlugin, block: blockPlugin, etag: doc?.etag, setEditError });
  const { pluginInfo } = plugin;
  const typeName = actionTypeOf(path, blockPlugin, pluginInfo?.namespace);

  const catalogVersion = useReloads("catalog");
  const { validation, checking } = useValidation(editsText && !isDoc, path, doc?.text, catalogVersion);
  const fileGraph = useMemo(() => graphOf(validation), [validation]);
  const edits = useCanvasEdits({ path, graph: fileGraph, graphKind, head: validation?.action, docRef, pending: file.pending, runEdit: readOnly ? refuseEdit : file.runEdit, setToast, setSelection });
  // The properties are shown or hidden for all files (mockup E30).
  const { panel, setPanel } = useProperties();
  const closeHelp = useRef<() => void>(() => undefined);
  const showNoteText = useCallback(() => {
    closeHelp.current();
    setPanel(true);
    setFocusField((f) => ({ key: "text", seq: (f?.seq ?? 0) + 1 }));
  }, [setPanel]);
  // The graph shown has a new note as well that is not in the file yet (E41).
  const notes = useNotes({ file: fileGraph, selection, setSelection, applyEdit: edits.applyEdit, onDelete: edits.onDelete, copy: edits.copy, showText: showNoteText });
  const { graph } = notes;
  // The panel below also lists the secrets a run needs and that have no value (E32c2).
  const secretProblems = props.secretProblems;
  const bottomProblems = useMemo(
    () => (secretProblems?.length ? [...(validation?.problems ?? []), ...secretProblems] : (validation?.problems ?? [])),
    [validation, secretProblems],
  );
  // A composite action can show a call from a run with the data of its steps (mockup E44a, state inner).
  const call = useCallView({ request: isAction ? props.showCall : null, graph, selection, setSelection, setBottomTab });
  const inner = !!call.view;
  useShowStep(props.showStep, graph, setSelection);
  const views = useViews({ initial: hasCanvas ? (props.initialView ?? "canvas") : "yaml", doc, graph, graphKind, selection, setSelection, setPanel, setFocusField });
  const { view, viewRef, cursor, showInYAML } = views;
  // The switches in the header and Ctrl+J for the panel below (mockup E30).
  useFilePanels({
    path,
    active,
    hasPanel: editsText && !!doc && (!!graph || !!validation),
    properties: isGraph && !!graph && view === "canvas",
    bottomTab,
    setBottomTab,
    available: (t) => (t === "preview" ? false : t === "data" ? graphKind === "workflow" && (!isAction || inner) : t !== "log" || (isGraph && !isAction)),
  });
  const onView = props.onView;
  useEffect(() => {
    if (hasCanvas) onView?.(path, view);
  }, [hasCanvas, onView, path, view]);

  useEffect(() => {
    if (!active) return;
    if (!doc) return onSummary(null);
    onSummary(statusText({ path, doc, view, traits, graph, test: test.result, cursor }));
  }, [active, doc, path, view, graph, onSummary, traits, cursor, test.result]);

  // While a rename from the panel is on its way, the canvas briefly has no selection; keep the new id.
  const renamedTo = useRef<string | null>(null);
  const onSelect = useCallback((next: Selection) => {
    if (viewRef.current !== "canvas") return;
    const ids = next.actions;
    const to = renamedTo.current;
    if (to && !ids.includes(to)) {
      if (ids.length === 0) return;
      renamedTo.current = null;
    }
    if (to && ids.includes(to)) renamedTo.current = null;
    setSelection((s) =>
      s.actions.length === ids.length && s.actions.every((id, i) => id === ids[i]) &&
      s.links.length === next.links.length && s.links.every((l, i) => l === next.links[i]) &&
      (s.notes ?? []).join() === (next.notes ?? []).join()
        ? s
        : next,
    );
  }, [viewRef]);
  const previews = usePreview({ path, selection, docRef, settle: file.settle, setBottomTab });
  const { endPreview } = previews;

  const runs = useFileRun({
    path,
    active,
    graph,
    graphKind,
    project: props.project,
    schemas: validation?.schemas,
    usesState: !!validation?.usesState,
    selection,
    setSelection,
    showRun: props.showRun,
    onRun,
    docRef,
    settle: file.settle,
    setBottomTab,
    setEditError,
    endPreview,
  });
  const { shownRun, requestRun } = runs;
  // "Open definition" in the tab "Data": the file of the composite action with this call of the run.
  const openInner = useCallback(
    (chain: CallRef[], actionId: string, type: string, n: number, entry: number) => {
      const from = call.view ?? (shownRun && { runId: shownRun.id, workflow: path, environment: shownRun.environment, started: shownRun.started });
      if (!from) return;
      const { runId, workflow, environment, started } = from;
      openCall({ path: compositeFile(type), runId, workflow, environment, started, chain: [...chain, { action: actionId, run: n, entry }] });
    },
    [call.view, shownRun, path],
  );
  const openExpression = useCallback((index: number) => {
    setSelection({ actions: [], links: [index] });
    setPanel(true);
    setFocusField((f) => ({ key: "when", seq: (f?.seq ?? 0) + 1, expand: true }));
  }, [setPanel]);

  // Copy, cut and paste work on an editable canvas (E16).
  const canvasEdit = isGraph && view === "canvas" && !!graph;
  useShortcuts({ active, isGraph, editsText, canvasEdit, selection, pointer: edits.pointer, save, doUndo, doRedo, requestRun: isAction ? noRun : requestRun, runFile: isTest ? () => void test.run() : isTrigger ? () => runTarget(path, setToast) : undefined, cancelRun: runs.cancelRun, copy: notes.copy, paste: edits.paste });
  // The type of a connection file, for F1 in its form and the tooltip of Test connection (mockup E15f).
  const connectionType = isConnection ? connectionTypeOf(doc?.text) : "";
  const helpState = useHelp({ path, active, enabled: isGraph || isConnection, graphKind, selection, graph, panel, view, connectionType });
  const { setHelp } = helpState;
  closeHelp.current = () => setHelp(null);

  // The palette can add actions (transforms) while an editable canvas is shown.
  const canEdit = isGraph && view === "canvas" && !!graph;
  const hasStart = !!graph?.actions?.some((a) => a.type === "core.start");
  useEffect(() => {
    if (active) onPalette(graphKind ? { path, kind: graphKind, editable: canEdit, hasStart } : null);
  }, [active, path, graphKind, canEdit, hasStart, onPalette]);

  const assist = useReference({
    path,
    active,
    fileKind,
    graphKind,
    doc,
    docRef,
    environments: props.project?.environments,
    onReference: props.onReference,
    request: props.request,
    flushTyping,
    runEdit: readOnly ? refuseEdit : file.runEdit,
    showInYAML,
  });

  if (!active) return null;

  if (state.status === "error") return <FileNotice path={path} code={state.code} message={state.message} />;

  const showInLog = (actionId: string) => {
    setBottomTab("log");
    setLogFocus((f) => ({ actionId, seq: (f?.seq ?? 0) + 1 }));
  };
  const fv: FileViewParts = {
    props,
    traits,
    file,
    validation,
    graph,
    views,
    edits,
    notes,
    showNoteText,
    runs,
    call,
    previews,
    plugin,
    test,
    help: helpState,
    assist,
    typeName,
    connectionType,
    editable: isGraph && !!graph && !readOnly,
    inner,
    selection,
    setSelection,
    panel,
    setPanel,
    onErrorChoices,
    testResult,
    setTestResult,
    toast,
    setToast,
    focusField,
    extracting,
    setExtracting,
    detecting,
    setDetecting,
    bottomTab,
    setBottomTab,
    bottomProblems,
    logFocus,
    checking,
    renamedTo,
    onSelect,
    showInLog,
    openInner,
    openExpression,
  };
  return (
    <WaitingInputs value={file.waiting}>
      <FileHeader fv={fv} />
      <div className="flex min-h-0 flex-1">
      <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
        <FileContent fv={fv} />
        <MatchFlash path={path} show={view === "yaml"} />
        <FileBottom fv={fv} />
      </div>
      <FileSide fv={fv} />
      </div>
      <FileViewDialogs fv={fv} />
    </WaitingInputs>
  );
}

/** Selects a transform once the canvas has it, e.g. the mapping a pipeline was opened from (mockup S56b, state open). */
function useShowStep(req: FileViewProps["showStep"], graph: Workflow | undefined, setSelection: (s: Selection) => void) {
  const done = useRef(0);
  useEffect(() => {
    if (!req || req.seq === done.current || !graph?.actions?.some((a) => a.id === req.id)) return;
    done.current = req.seq;
    setSelection({ actions: [req.id], links: [] });
  }, [req, graph, setSelection]);
}

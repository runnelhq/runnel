import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { blockName, blocksOf, isYAML, kindOf } from "../files";
import { graphOf, type GraphKind, type Problem } from "../workflow";
import type { Selection } from "./Canvas";
import type { BottomTab } from "./BottomPanel";
import { RunDialog } from "./RunDialog";
import { RunInfoBar } from "./RunInfoBar";
import { DetectFieldsDialog } from "./DetectFieldsDialog";
import { AcceptDialog } from "./AcceptDialog";
import { ExtractDialog } from "./ExtractDialog";
import { TryContext } from "../tryit";
import { previewRun } from "../preview";
import type { ProjectInfo } from "../api";
import { loadRunSettings, saveRunSettings, type RunView } from "../run";
import { CodeView } from "./CodeView";
import { ConnectionForm, TestButton, type TestResult } from "./ConnectionForm";
import { PluginActions, PluginView, TrustDialog } from "./PluginView";
import { pluginFile, pluginOfFolder, reloadPlugin, untrustPlugin } from "../plugins";
import { TriggerForm } from "./TriggerForm";
import { Canvas, MarkdownView, SettingsForm, YamlEditor, preloadFields } from "./lazy";
import { HelpPanel } from "./HelpPanel";
import { MatchFlash } from "./SearchPanel";
import { PropertiesPanel } from "./PropertiesPanel";
import type { OnErrorChoices } from "./properties/types";
import type { PaletteTarget } from "./Palette";
import type { ReferenceAction, ReferenceTarget } from "./ReferencePanel";
import { refreshCatalog, useCatalogVersion } from "../catalog";
import { ViewSwitch } from "./fileview/controls";
import { EditButtons, EditError, FileBar, RunButtons, RunTargetButton, RunTestButton, runBlocked } from "./fileview/FileBar";
import { useTestFile } from "./fileview/useTestFile";
import { statusLook } from "../tests";
import { TestView } from "./TestView";
import { FileBottomPanel } from "./fileview/FileBottomPanel";
import { ConflictDialog, UnsavedDialog } from "./fileview/FileDialogs";
import { FileNotice, NotAGraph, PluginBlockNotice } from "./fileview/notices";
import { ToastMessage, useToast } from "./fileview/ToastMessage";
import { noFiles, type FileHandle, type View } from "./fileview/types";
import { useCanvasEdits } from "./fileview/useCanvasEdits";
import { useDocument, useValidation } from "./fileview/useDocument";
import { useFileRun } from "./fileview/useFileRun";
import { useCallView } from "./fileview/useCallView";
import { CallBar } from "./fileview/CallBar";
import { openCall, type CallView } from "../calls";
import { compositeFile } from "../catalog";
import type { CallRef } from "../stepdata";
import { usePluginFile } from "./fileview/usePluginFile";
import { usePreview } from "./fileview/usePreview";
import { useReference } from "./fileview/useReference";
import { useHelp, useShortcuts } from "./fileview/useShortcuts";
import { useFilePanels, useProperties } from "./fileview/useFilePanels";
import { useViews } from "./fileview/useViews";

/** Summary of the shown file for the status bar, e.g. "YAML · UTF-8 · 40 lines". */
export function fileSummary(path: string, text: string, encoding: string): string {
  const lines = text.replace(/\r\n?/g, "\n").replace(/\n$/, "").split("\n").length;
  return [isYAML(path) ? "YAML" : /\.md$/i.test(path) ? "Markdown" : "Text", encoding, `${lines} ${lines === 1 ? "line" : "lines"}`].join(" · ");
}

/** A composite action does not run on its own ("Try…" comes with E44b3). */
const noRun = () => {};
/** The edits of a file that is read only change nothing (S129c). */
const refuseEdit = async () => null;

/** The path of an input as written, if it has variables (shown in "Detect fields"). */
function rawPathOf(v: unknown): string | undefined {
  return typeof v === "string" && v.includes("${") ? v : undefined;
}

/**
 * Shows one file. Workflows and pipelines (S25a) open as canvas and can be edited there (E6a, E6b): every change
 * is applied to the text by the server; undo/redo keep text versions; saving uses the
 * ETag and asks what to do when the file was changed elsewhere. Other files are read-only.
 * The view stays mounted while its tab is open, so that unsaved changes survive tab switches.
 * The parts live in fileview/: the text and saving (useDocument), the edits of the canvas (useCanvasEdits),
 * running (useFileRun), the data preview (usePreview), canvas and YAML view (useViews), shortcuts and help
 * (useShortcuts), the file bar (FileBar).
 */
export function FileView(props: {
  path: string;
  active: boolean;
  projectDir: string | null;
  project: ProjectInfo | null;
  /** The run of this file to show in the status bar (only called while the tab is active). */
  onRun: (run: RunView | null) => void;
  epoch: number;
  onSummary: (summary: string | null) => void;
  onPalette: (target: PaletteTarget | null) => void;
  onDirty: (path: string, dirty: boolean) => void;
  onRegister: (path: string, handle: FileHandle | null) => void;
  onReloadExplorer: () => void;
  /** Secrets without a value that a run of this file needs (E32c2), for the tab "Problems". */
  secretProblems?: Problem[];
  /** Files of the project (paths), for the links of a document (E17). */
  files?: Set<string>;
  /** Opens a file of the project in its tab, e.g. from a link of a document. */
  onOpenFile?: (path: string) => void;
  /** Reports the open project.yaml, environment or trigger for the reference (E18b). */
  onReference?: (target: ReferenceTarget | null) => void;
  /** A request of the reference for this file: go to a line, insert a field or a variable. */
  request?: { seq: number; action: ReferenceAction } | null;
  /** Variables used but not set for this environment (E18b): a warning badge. */
  variableWarning?: { count: number; text: string } | null;
  /** A run of the run history to show on the canvas (S26e2); seq changes with every request. */
  showRun?: { id: string; seq: number } | null;
  /** A call of this composite action in a run to show on its canvas (mockup E44a, state inner); seq changes with every request. */
  showCall?: (CallView & { seq: number }) | null;
  /** Opens the list of runs filtered by this file. */
  onRunsOf?: (path: string) => void;
  /** Shows a run in the list of runs, e.g. the run whose end started an after trigger (S74d). */
  onShowRun?: (id: string) => void;
  /** The remembered view of the tab (mockup E35), and where changes of the view go. */
  initialView?: View;
  onView?: (path: string, view: View) => void;
}) {
  const { path, active, epoch, onSummary, onPalette, onDirty, onRegister, onRun } = props;
  const fileKind = kindOf(path);
  // Workflows and pipelines are graphs: shown on the canvas and edited there. A composite action
  // (ADR 0034, E44b2b1) is a workflow inside, with its head in the properties panel; it does not run on its own.
  const isAction = fileKind === "action";
  // A composite action in the folder of a plugin (S129c) opens read only: a change would take
  // the approval of the plugin back. Its type is <namespace>.<name>.
  const blockPlugin = isAction ? pluginOfFolder(path, props.files ?? noFiles) : null;
  const readOnly = blockPlugin !== null;
  const graphKind: GraphKind | null = fileKind === "workflow" || fileKind === "pipeline" ? fileKind : isAction ? "workflow" : null;
  const isGraph = graphKind !== null;
  // Files edited as text in the YAML view (E9, E10): graphs and the other files of a project.
  // Documents (E17) show "canvas" as the formatted view ("Preview") and "yaml" as the text.
  const isDoc = fileKind === "document";
  const isPlugin = fileKind === "plugin";
  const isTest = fileKind === "test";
  const editsText = isGraph || isDoc || fileKind === "project" || fileKind === "environment" || fileKind === "trigger" || fileKind === "connection" || isPlugin || fileKind === "test";
  const isConnection = fileKind === "connection";
  const isTrigger = fileKind === "trigger";
  const settingsKind = fileKind === "environment" || fileKind === "project" ? fileKind : null;
  // Connections, triggers, environments and project.yaml open as a form (mockups S39b,
  // E20), <name>.plugin.yaml as the overview of its plugin (S52b1); "canvas" is the form there.
  const isForm = isConnection || isTrigger || settingsKind !== null || isPlugin;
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
  // The actions being saved as a building block (E45).
  const [extracting, setExtracting] = useState<string[] | null>(null);
  // The transform whose fields are being detected (S46).
  const [detecting, setDetecting] = useState<string | null>(null);
  // The choices of settings.onError (S72b): the workflows of the project and that of project.yaml.
  const projectOnError = props.project?.onError;
  const onErrorChoices = useMemo<OnErrorChoices>(
    () => ({ workflows: blocksOf(props.files ?? noFiles, "workflow"), project: projectOnError, self: path }),
    [props.files, projectOnError, path],
  );

  const file = useDocument(path, epoch, onDirty, onRegister);
  const { state, doc, dirty, docRef, setText, doUndo, doRedo, save, setEditError, flushTyping } = file;
  const test = useTestFile({ path, isTest, save, reload: () => file.load(true), setEditError });
  const plugin = usePluginFile({ path, isPlugin, block: blockPlugin, epoch, etag: doc?.etag, onReloadExplorer: props.onReloadExplorer, setEditError });
  const { plugins, pluginInfo, pluginAction } = plugin;
  const typeName = blockPlugin ? `${pluginInfo?.namespace ?? blockPlugin}.${blockName(path)}` : `project.${blockName(path)}`;

  const catalogVersion = useCatalogVersion();
  const { validation, checking } = useValidation(editsText && !isDoc, path, doc?.text, catalogVersion);
  const graph = useMemo(() => graphOf(validation), [validation]);
  // The panel below also lists the secrets a run needs and that have no value (E32c2).
  const secretProblems = props.secretProblems;
  const bottomProblems = useMemo(
    () => (secretProblems?.length ? [...(validation?.problems ?? []), ...secretProblems] : (validation?.problems ?? [])),
    [validation, secretProblems],
  );
  // A composite action can show a call from a run with the data of its steps (mockup E44a, state inner).
  const call = useCallView({ request: isAction ? props.showCall : null, graph, epoch, selection, setSelection, setBottomTab });
  const inner = !!call.view;
  const steps = graphKind === "pipeline" ? "transforms" : "actions";
  const hasCanvas = isGraph || isDoc || isForm || isTest;
  // The properties are shown or hidden for all files (mockup E30).
  const { panel, setPanel } = useProperties();
  const views = useViews({ initial: hasCanvas ? (props.initialView ?? "canvas") : "yaml", doc, graph, graphKind, selection, setSelection, setPanel, setFocusField });
  const { view, viewRef, cursor, cursorLine, showInYAML, switchView } = views;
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
    onSummary(
      view === "canvas" && isTest && test.result?.target
        ? `Test · ${test.result.target.kind} ${test.result.target.name} · ${statusLook[test.result.status].symbol} ${test.result.status}`
        : view === "canvas" && graph
        ? `${graph.kind === "pipeline" ? "Pipeline" : isAction ? "Composite action" : "Workflow"} · ${graph.actions?.length ?? 0} ${steps} · ${graph.links?.length ?? 0} links`
        : fileSummary(path, doc.text, doc.encoding) + (view === "yaml" && editsText && cursor ? ` · ${cursor}` : ""),
    );
  }, [active, doc, path, view, graph, steps, onSummary, editsText, cursor, isAction, isTest, test.result]);

  const edits = useCanvasEdits({ path, graph, graphKind, head: validation?.action, docRef, pending: file.pending, runEdit: readOnly ? refuseEdit : file.runEdit, setToast, setSelection });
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
      s.links.length === next.links.length && s.links.every((l, i) => l === next.links[i])
        ? s
        : next,
    );
  }, [viewRef]);
  const { preview, setPreview, startPreview, endPreview } = usePreview({ path, selection, docRef, pending: file.pending, flushTyping, setBottomTab });

  const runs = useFileRun({
    path,
    epoch,
    active,
    graph,
    graphKind,
    project: props.project,
    schemas: validation?.schemas,
    selection,
    setSelection,
    showRun: props.showRun,
    onRun,
    docRef,
    flushTyping,
    setBottomTab,
    setEditError,
    endPreview,
  });
  const { run, shownRun, linkResults, showLink, showData, requestRun, proceedRun, unsavedAsk } = runs;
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
  useShortcuts({ active, isGraph, editsText, canvasEdit, selection, pointer: edits.pointer, save, doUndo, doRedo, requestRun: isAction ? noRun : requestRun, runTest: isTest ? () => void test.run() : undefined, cancelRun: runs.cancelRun, copy: edits.copy, paste: edits.paste });
  // The type of a connection file, for F1 in its form and the tooltip of Test connection (mockup E15f).
  const connectionType = isConnection ? (/^type:[ \t]*["']?([\w.-]+)/m.exec(doc?.text ?? "")?.[1] ?? "") : "";
  const { help, setHelp } = useHelp({ active, enabled: isGraph || isConnection, graphKind, selection, graph, panel, view, connectionType });

  // The palette can add actions (transforms) while an editable canvas is shown.
  const canEdit = isGraph && view === "canvas" && !!graph;
  const hasStart = !!graph?.actions?.some((a) => a.type === "core.start");
  useEffect(() => {
    if (active) onPalette(graphKind ? { kind: graphKind, editable: canEdit, hasStart } : null);
  }, [active, graphKind, canEdit, hasStart, onPalette]);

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
    setText,
    showInYAML,
  });

  if (!active) return null;

  if (state.status === "error") return <FileNotice path={path} code={state.code} message={state.message} onReloadExplorer={props.onReloadExplorer} />;

  const editable = isGraph && !!graph && !readOnly;
  const showPanel = isGraph && !!graph && view === "canvas" && panel;
  // "Show <id> in YAML" only while the help is that of the selected step (decision for mockup E15c).
  const helpStep =
    help?.step && help.kind === graphKind && selection.actions.length === 1 && selection.actions[0] === help.step && graph?.actions?.find((a) => a.id === help.step)?.type === help.type
      ? help.step
      : undefined;
  const showInLog = (actionId: string) => {
    setBottomTab("log");
    setLogFocus((f) => ({ actionId, seq: (f?.seq ?? 0) + 1 }));
  };
  return (
    <>
      <FileBar
        path={path}
        projectDir={props.projectDir}
        compact={isGraph && !isAction}
        typeName={isAction && graph ? typeName : undefined}
        readOnly={blockPlugin ? `A composite action of plugin ${blockPlugin}: a change would take the approval of the plugin back` : undefined}
        narrow={isConnection && !!help}
        editsText={editsText}
        validation={validation}
        variableWarning={props.variableWarning}
        // While the file is checked for the first time, also on the canvas (mockup E39).
        checking={editsText && ((view === "yaml" && (file.typing || checking)) || (isGraph && !graph && !validation))}
        openProblems={editsText ? () => setBottomTab("problems") : undefined}
      >
        {graphKind && !isAction && (
          <RunButtons running={runs.running} blocked={runBlocked(graphKind, validation, !!graph)} onRun={requestRun} onCancel={() => void runs.cancelRun()} />
        )}
        {isConnection && <TestButton name={blockName(path)} type={connectionType} onResult={setTestResult} />}
        {isPlugin && pluginInfo && (
          <PluginActions
            info={pluginInfo}
            canTrust={plugins.info?.canTrust ?? true}
            onTrust={() => plugin.setTrusting("dialog")}
            onUntrust={() => void pluginAction(() => untrustPlugin(pluginInfo.name), "The approval was not removed")}
            onRetry={() => void pluginAction(() => reloadPlugin(pluginInfo.name), "The plugin was not checked again")}
          />
        )}
        {isTrigger && <RunTargetButton path={path} dirty={dirty} onToast={setToast} />}
        {isTest && <RunTestButton running={test.running} dirty={dirty} onRun={() => void test.run()} />}
        {editsText && !readOnly && <EditButtons canUndo={file.canUndo} canRedo={file.canRedo} dirty={dirty} onUndo={doUndo} onRedo={doRedo} onSave={() => void save()} />}
        {isDoc && <ViewSwitch view={view} onView={switchView} document />}
        {isTest && <ViewSwitch view={view} onView={switchView} test />}
        {isForm && <ViewSwitch view={view} onView={switchView} form overview={isPlugin} />}
        {isGraph && <ViewSwitch view={view} onView={switchView} pipeline={graphKind === "pipeline"} notAGraph={!!validation && !graph} />}
      </FileBar>
      {file.editError && <EditError message={file.editError} onDismiss={() => setEditError(null)} />}
      {blockPlugin && <PluginBlockNotice plugin={blockPlugin} version={pluginInfo?.version} onOpenPlugin={() => props.onOpenFile?.(pluginFile(blockPlugin))} />}
      {isGraph && run?.history && (
        <RunInfoBar
          run={run}
          path={path}
          changes={runs.changes}
          onOpenRun={(id) => void runs.openHistoryRun(id)}
          onRunsOf={() => props.onRunsOf?.(path)}
          onHide={runs.hideRun}
        />
      )}
      {isAction && view === "canvas" && <CallBar call={call} onOpenRuns={(w) => props.onRunsOf?.(w)} />}
      <div className="flex min-h-0 flex-1">
      <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
        {!doc ? (
          <div className="flex-1" aria-busy="true" />
        ) : view === "canvas" && isConnection ? (
          <ConnectionForm
            path={path}
            text={doc.text}
            problems={validation?.problems ?? []}
            result={testResult}
            onHelp={(type) => setHelp({ type, kind: "connection", back: false })}
            runEdit={file.runEdit}
            onError={setEditError}
          />
        ) : view === "canvas" && isPlugin ? (
          <PluginView
            info={pluginInfo}
            error={plugins.error}
            serviceApprovals={plugins.info?.serviceApprovals ?? false}
            canTrust={plugins.info?.canTrust ?? true}
            onTrust={() => plugin.setTrusting("dialog")}
            onRetry={() => pluginInfo && void pluginAction(() => reloadPlugin(pluginInfo.name), "The plugin was not checked again")}
            onOpenFile={(p) => props.onOpenFile?.(p)}
          />
        ) : view === "canvas" && isTrigger ? (
          <TriggerForm
            path={path}
            text={doc.text}
            saved={!dirty}
            problems={validation?.problems ?? []}
            files={props.files ?? noFiles}
            onText={(next) => setText(next, "push")}
            runEdit={file.runEdit}
            onError={setEditError}
            onOpenFile={props.onOpenFile}
            onShowRun={props.onShowRun}
          />
        ) : view === "canvas" && settingsKind ? (
          <SettingsForm
            kind={settingsKind}
            path={path}
            text={doc.text}
            saved={!dirty}
            projectDir={props.projectDir}
            problems={validation?.problems ?? []}
            workflows={onErrorChoices.workflows}
            runEdit={file.runEdit}
            onError={setEditError}
          />
        ) : view === "canvas" && isTest ? (
          <TestView
            path={path}
            text={doc.text}
            result={test.result}
            running={test.running}
            focusLine={views.focusLine}
            onRun={() => void test.run()}
            onAccept={() => void test.startAccept()}
            onOpenFile={(p) => props.onOpenFile?.(p)}
            onShowInYAML={showInYAML}
          />
        ) : view === "canvas" && isDoc ? (
          <MarkdownView text={doc.text} path={path} files={props.files ?? noFiles} onOpen={(p) => props.onOpenFile?.(p)} />
        ) : view === "yaml" && editsText && !readOnly ? (
          <YamlEditor
            text={doc.text}
            markdown={isDoc}
            problems={validation?.problems ?? []}
            focus={views.yamlFocus}
            assist={isDoc ? undefined : assist}
            onChange={(next) => setText(next, "push")}
            onPending={file.onPending}
            onUndo={doUndo}
            onRedo={doRedo}
            registerFlush={(f) => (flushTyping.current = f)}
            onCursor={(line, column, selected) => {
              cursorLine.current = line;
              views.setCursor(`Ln ${line}, Col ${column}` + (selected > 0 ? ` (${selected} selected)` : ""));
            }}
          />
        ) : view === "yaml" ? (
          <CodeView text={doc.text} yaml={isYAML(path)} focusLine={views.focusLine} />
        ) : graph ? (
          <Canvas
            workflow={graph}
            defaultJoin={props.project?.defaultJoin}
            problems={validation?.problems ?? []}
            onShowInYAML={showInYAML}
            onMove={editable ? edits.onMove : undefined}
            onDelete={editable ? edits.onDelete : undefined}
            onAdd={editable ? edits.onAdd : undefined}
            onRename={editable ? edits.onRename : undefined}
            onConnect={editable ? edits.onConnect : undefined}
            onInsert={editable ? (a, l, p) => void edits.onInsert(a, l, p) : undefined}
            onLinkKind={editable ? edits.onLinkKind : undefined}
            onClipboard={editable ? (op, ids) => void edits.copy(ids, op === "cut") : undefined}
            onExtract={editable && graphKind === "workflow" && !isAction ? setExtracting : undefined}
            onPaste={editable ? edits.pasteFromMenu : undefined}
            canPaste={edits.canPaste}
            pointer={edits.pointer}
            renaming={edits.renaming}
            onRenaming={edits.setRenaming}
            onSelect={onSelect}
            selection={selection}
            problemsInPanel={showPanel}
            run={inner ? call.run : preview?.result && graph ? previewRun(preview.result, graph, preview.upTo) : shownRun}
            stepData={inner ? call.stepData : preview ? undefined : runs.stepData}
            onShowData={inner ? call.showData : showData}
            links={inner ? call.linkResults : preview ? null : linkResults}
            card={runs.cardRequest}
            onOpenExpression={editable ? openExpression : undefined}
            preview={preview ? { upTo: preview.upTo, limit: preview.limit, onClose: endPreview } : null}
          />
        ) : validation ? (
          <NotAGraph path={path} kind={graphKind ?? "workflow"} validation={validation} onShowYAML={showInYAML} />
        ) : (
          <div className="runnel-canvas flex-1" aria-busy="true" />
        )}
        <MatchFlash path={path} show={view === "yaml"} />
        {editsText && doc && (graph || validation) && (
          <FileBottomPanel
            workflow={graph ?? null}
            defaultJoin={props.project?.defaultJoin}
            pipeline={graphKind === "pipeline"}
            log={isGraph && !isAction}
            graphKind={isAction ? null : graphKind}
            preview={preview}
            setPreview={setPreview}
            startPreview={startPreview}
            endPreview={endPreview}
            runs={runs}
            call={isAction ? { state: call, type: typeName } : null}
            onOpenCall={openInner}
            onShowInLog={showInLog}
            onOpenRuns={() => props.onRunsOf?.(path)}
            testTarget={!isAction && (graphKind === "pipeline" || graphKind === "workflow") ? { kind: graphKind, name: blockName(path) } : null}
            onOpenFile={(p) => props.onOpenFile?.(p)}
            onReloadExplorer={props.onReloadExplorer}
            problems={bottomProblems}
            tab={bottomTab}
            onTab={setBottomTab}
            onOpen={views.openProblem}
            onOpenPlugin={(name) => props.onOpenFile?.(pluginFile(name))}
            run={run}
            logFocus={logFocus}
            onSelectAction={(id) => {
              setSelection({ actions: [id], links: [] });
              setPanel(true);
            }}
          />
        )}
        {toast && (
          <ToastMessage
            toast={toast}
            onUndo={() => {
              doUndo();
              setToast(null);
            }}
          />
        )}
      </div>
      {help && (graph || isConnection) ? (
        <HelpPanel
          target={{ ...help, step: helpStep }}
          onOpen={(type, kind) => setHelp((h) => ({ type, kind, back: h?.back ?? false, step: h?.step }))}
          onClose={() => setHelp(null)}
          onShowInYAML={views.stepInYAML}
        />
      ) : showPanel && graph && (
        <TryContext.Provider value={runs.trySource}>
        <PropertiesPanel
          workflow={graph}
          head={validation?.action}
          path={path}
          plugin={
            blockPlugin
              ? { name: blockPlugin, type: typeName, uses: pluginInfo ? pluginInfo.uses.filter((u) => u.kind === "action" && u.type === typeName) : null }
              : undefined
          }
          defaultJoin={props.project?.defaultJoin}
          onOpenPlugin={(name) => props.onOpenFile?.(pluginFile(name))}
          schemas={validation?.schemas}
          selected={selection}
          problems={validation?.problems ?? []}
          focus={focusField}
          run={inner ? null : shownRun}
          links={inner ? null : linkResults}
          innerOf={call.view?.chain.at(-1)?.action}
          onShowLink={showLink}
          onShowInLog={showInLog}
          onShowData={graphKind === "workflow" && !isAction ? showData : undefined}
          onSet={edits.onSet}
          onSetWorkflow={edits.onSetWorkflow}
          onSetMap={edits.onSetMap}
          onSetList={edits.onSetList}
          onHelp={(id) => {
            const type = graph.actions?.find((a) => a.id === id)?.type;
            if (type && graphKind) setHelp({ type, kind: graphKind, back: true, step: id });
          }}
          onSetTexts={edits.onSetTexts}
          onEntry={(e) => void edits.onEntry(e)}
          onLinkChange={edits.onLinkChange}
          onDeleteLink={(index) => void edits.onDelete([], [index])}
          onRename={(from, to) => {
            renamedTo.current = to;
            setSelection({ actions: [to], links: [] });
            edits.onRename(from, to);
          }}
          onHide={() => setPanel(false)}
          onErrorChoices={onErrorChoices}
          onDetectFields={graphKind === "pipeline" ? setDetecting : undefined}
          onPreview={graphKind === "pipeline" ? (id) => void startPreview(id, preview?.limit) : undefined}
        />
        </TryContext.Provider>
      )}
      </div>
      {detecting && doc && (
        <DetectFieldsDialog
          path={path}
          content={doc.text}
          transform={detecting}
          rawPath={rawPathOf(graph?.actions?.find((a) => a.id === detecting)?.with?.path)}
          onCancel={() => setDetecting(null)}
          onWrite={(fields) => {
            const id = detecting;
            setDetecting(null);
            void edits.onWriteFields(id, fields);
          }}
        />
      )}
      {runs.runDialog && (
        <RunDialog
          path={path}
          project={props.project}
          parameters={graph?.parameters ?? []}
          initial={loadRunSettings(path)}
          onCancel={() => runs.setRunDialog(false)}
          onRun={(settings) => {
            runs.setRunDialog(false);
            saveRunSettings(path, settings);
            void runs.doRun(settings);
          }}
        />
      )}
      {unsavedAsk && (
        <UnsavedDialog
          path={path}
          onCancel={() => runs.setUnsavedAsk(null)}
          onRunSaved={() => {
            const { dialog } = unsavedAsk;
            runs.setUnsavedAsk(null);
            proceedRun(dialog);
          }}
          onSaveAndRun={async () => {
            const { dialog } = unsavedAsk;
            runs.setUnsavedAsk(null);
            if (await save()) proceedRun(dialog);
          }}
        />
      )}
      {plugin.trusting && pluginInfo && (
        <TrustDialog p={pluginInfo} projectDir={props.projectDir ?? undefined} busy={plugin.trusting === "busy"} onTrust={() => void plugin.trust()} onCancel={() => plugin.setTrusting(null)} />
      )}
      {test.accept && (
        <AcceptDialog
          state={test.accept}
          workflow={test.result?.target?.kind === "workflow"}
          onCancel={test.cancelAccept}
          onAccept={(again) => void test.confirmAccept(again)}
        />
      )}
      {extracting && doc && (
        <ExtractDialog
          key={extracting.join(",")}
          path={path}
          content={doc.text}
          etag={doc.etag}
          ids={extracting}
          actionIds={(graph?.actions ?? []).map((a) => a.id)}
          folders={actionFolders(props.files)}
          onCancel={() => setExtracting(null)}
          onSelect={(ids) => {
            setSelection({ actions: ids, links: [] });
            setExtracting(ids);
          }}
          onSaved={(res, step) => {
            setExtracting(null);
            file.load(true);
            props.onReloadExplorer();
            refreshCatalog();
            setSelection({ actions: [], links: [] });
            setToast({
              text: `Created ${res.file} and put ${step} in place of ${extracting.length} ${extracting.length === 1 ? "action" : "actions"}`,
              detail: "both files are saved",
              status: "ok",
              open: { label: "Open building block", path: res.file },
            });
          }}
        />
      )}
      {file.conflict && (
        <ConflictDialog
          path={path}
          onCancel={() => file.setConflict(false)}
          onReload={() => {
            file.setConflict(false);
            file.load(true); // discards the unsaved changes on purpose
          }}
          onOverwrite={() => void save(true)}
        />
      )}
    </>
  );
}

/** The folders the new file of a building block can go into: actions first, then those with composite actions (E45). */
function actionFolders(files?: Set<string>): string[] {
  const folders = new Set(["actions"]);
  for (const f of files ?? []) if (f.endsWith(".action.yaml") && f.includes("/")) folders.add(f.slice(0, f.lastIndexOf("/")));
  return [...folders];
}


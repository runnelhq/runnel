import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useConnection } from "./api";
import { Explorer } from "./components/Explorer";
import { ErrorBoundary, PanelError } from "./components/ErrorBoundary";
import type { FileHandle } from "./components/fileview/types";
import { Header } from "./components/Header";
import { ShortcutsDialog, useShortcutsKey } from "./components/ShortcutsDialog";
import { QuickOpen } from "./components/QuickOpen";
import { SearchBottomPanel } from "./components/BottomPanel";
import { SearchContext, useSearchState, type SearchMatch } from "./search";
import { Palette, type PaletteTarget } from "./components/Palette";
import { ReferencePanel, type ReferenceAction, type ReferenceTarget } from "./components/ReferencePanel";
import { missingSecrets, openFileEvent, secretProblems, setSecretEvent, useSecrets, useTriggerTargets, useVariables } from "./reference";
import { useSecretActions } from "./components/SecretField";
import { RecipePanel } from "./components/templates/RecipePanel";
import type { CreatedTemplate } from "./templates";
import { openCallEvent, type CallView } from "./calls";
import { openMappingRunEvent } from "./mapping";
import type { MappingOf } from "./run";
import { ResizeHandle, Splitter, useExplorerHeight } from "./components/Splitter";
import { PanelsContext, PropertiesWidth, useLayoutWidths, usePanels } from "./panels";
import { LayoutSwitches } from "./components/LayoutSwitches";
import { StatusBar } from "./components/StatusBar";
import { Tabs } from "./components/Tabs";
import { blockKindOf, fullPath, kindOf, setProjectFiles } from "./files";
import type { RunView } from "./run";
import { runsTab, useRunningCount } from "./runs";
import { useTriggers } from "./forms";
import { useTheme } from "./theme";
import { useShellKeys, useTabMemory, useWindowEvent } from "./app/hooks";
import { useMappingOrigins } from "./app/useMappingOrigins";
import { CreatedToast, NoFile, SaveChanges } from "./app/Start";
import { sidePanelOf } from "./app/sidePanel";
import { filesOf } from "./app/tabs";
import { useTabs } from "./app/useTabs";
import { useProject } from "./app/useProject";
import { TabContents } from "./app/TabContents";

// Editor shell after the approved mockups E4–E6b (design/mockups/): header, explorer and
// palette, tabs with file views (workflows editable on the canvas), status bar.
// openFirst is the file to open at the start instead of the README.md (a new project, R10).
export function App(props: { openFirst?: string }) {
  const [theme, setTheme] = useTheme();
  const { state, epoch, runsTick } = useConnection();
  // The list of runs (S26e1) follows runs that start and end; after a reconnect it loads again.
  const runsKey = epoch * 1_000_000 + runsTick;
  const running = useRunningCount(runsKey);
  const { project, projectLoaded, version, tree, treeError, varsKey, bumpVars, loadProject, loadTree } = useProject(epoch);
  const [dragging, setDragging] = useState(false);
  const [summary, setSummary] = useState<string | null>(null);
  const [paletteTarget, setPaletteTarget] = useState<PaletteTarget | null>(null);
  // The lower part of the sidebar follows the open file (mockup E18): the palette for
  // workflows and pipelines, the reference for project.yaml, environments and triggers.
  const [reference, setReference] = useState<ReferenceTarget | null>(null);
  const [request, setRequest] = useState<{ path: string; seq: number; action: ReferenceAction } | null>(null);
  const variables = useVariables(varsKey);
  // Missing values of secrets: ⚠ with their number at project.yaml (mockup S39f).
  const secretsInfo = useSecrets(`${epoch}:${varsKey}`);
  const secretsMissing = missingSecrets(secretsInfo);
  // "Set secret…" in the problems of a file (E32c2) opens the dialog of the secret field.
  const secretActions = useSecretActions(secretsInfo);
  const setSecret = secretActions.set;
  useWindowEvent<{ name: string; env: string }>(setSecretEvent, ({ name, env }) => {
    const secret = secretsInfo?.secrets.find((s) => s.name === name);
    if (secret) setSecret({ env, secret }, false);
  });
  // A template just created (E32c2): its recipe beside the canvas and a message.
  const [recipe, setRecipe] = useState<CreatedTemplate | null>(null);
  const [createdToast, setCreatedToast] = useState<CreatedTemplate | null>(null);
  useEffect(() => {
    if (!createdToast) return;
    const t = setTimeout(() => setCreatedToast(null), 8000);
    return () => clearTimeout(t);
  }, [createdToast]);
  // "New from template…", "New workflow" or "New pipeline" from the start of an empty project.
  const [createRequest, setCreateRequest] = useState<{ what: "template" | "workflow" | "pipeline"; seq: number } | null>(null);
  const requestCreate = (what: "template" | "workflow" | "pipeline") => setCreateRequest((r) => ({ what, seq: (r?.seq ?? 0) + 1 }));
  const [run, setRun] = useState<RunView | null>(null);
  const triggers = useTriggers(`${epoch}:${varsKey}`);
  // The secrets without a value per open file, for its tab "Problems" (E32c2).
  const triggerTargets = useTriggerTargets(secretsInfo);
  // A run of the history to open on the canvas, and a filter for the list of runs (S26e2).
  const [showRun, setShowRun] = useState<{ path: string; id: string; seq: number; mapping?: MappingOf } | null>(null);
  // A call of a composite action to show in its file, from the tab "Data" (mockup E44a, state inner).
  const [showCall, setShowCall] = useState<(CallView & { seq: number }) | null>(null);
  const [runsRequest, setRunsRequest] = useState<{ filter: { path?: string }; select?: string; seq: number } | null>(null);
  // "Reveal in explorer" (E21): the explorer opens the folders of the file and shows its row.
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  useShortcutsKey(useCallback(() => setShortcutsOpen(true), []));
  const [reveal, setReveal] = useState<{ path: string; seq: number } | null>(null);
  // Quick open (Ctrl+P) and the search in the project (Ctrl+Shift+F), mockup E28.
  const [quickOpen, setQuickOpen] = useState(false);
  // Files changed outside their tab (references updated when moving, E12) load again.
  const [reloads, setReloads] = useState<Record<string, number>>({});
  const handles = useRef(new Map<string, FileHandle>());
  // The height of the explorer can be changed; the palette takes the rest.
  const [explorerHeight, setExplorerHeight] = useExplorerHeight();
  // Hidden panels and the maximized canvas (mockup E30).
  const panels = usePanels();
  const widths = useLayoutWidths(panels.sidebar);
  const sidebar = useRef<HTMLElement>(null);
  const explorer = useRef<HTMLDivElement>(null);

  const onSaved = useCallback(
    (path: string) => {
      if (path === "project.yaml" || kindOf(path) === "environment") loadProject();
      else bumpVars();
    },
    [loadProject, bumpVars],
  );
  const { tabs, active, setActive, views, onView, dirty, onDirty, open, closeNow, closeMany, closing, nextClosing, cancelClosing, ...tabActions } = useTabs(onSaved);
  const secretProblemsOf = useMemo(
    () => new Map(tabs.map((path) => [path, secretProblems(secretsInfo, triggerTargets, path)])),
    [tabs, secretsInfo, triggerTargets],
  );
  const onRegister = useCallback((path: string, handle: FileHandle | null) => {
    if (handle) handles.current.set(path, handle);
    else handles.current.delete(path);
  }, []);

  // A match of the search opens its file in the YAML view with the match selected (mockup E28).
  const openMatch = useCallback(
    (m: SearchMatch) => {
      open(m.path);
      setRequest((r) => ({ path: m.path, seq: (r?.seq ?? 0) + 1, action: { op: "goto", path: m.path, line: m.line, from: m.from, to: m.to } }));
    },
    [open],
  );
  const search = useSearchState(openMatch);
  const { show: showSearch, step: stepSearch } = search;
  const { toggleSidebar, toggleBottom, toggleProperties, toggleMaximize } = panels;
  useShellKeys({
    quickOpen: () => setQuickOpen((o) => !o),
    search: () => {
      setQuickOpen(false);
      showSearch();
    },
    step: stepSearch,
    toggleSidebar,
    toggleBottom,
    toggleProperties,
    maximize: toggleMaximize,
  });
  // Secret fields open files and the overview of the secrets by an event (mockup S39f).
  useWindowEvent<string>(openFileEvent, open);
  const { origins, showStep } = useMappingOrigins(tabs, open);
  // "Open with these counts" of a mapping: its pipeline with the run of the mapping (mockup S56b, state inner).
  useWindowEvent<{ path: string; mapping: MappingOf }>(openMappingRunEvent, (v) => {
    open(v.path);
    setShowRun((r) => ({ path: v.path, id: v.mapping.run, mapping: v.mapping, seq: (r?.seq ?? 0) + 1 }));
  });
  useWindowEvent<CallView>(openCallEvent, (v) => {
    open(v.path);
    setShowCall((c) => ({ ...v, seq: (c?.seq ?? 0) + 1 }));
  });
  // Requests of the reference go to their file, which opens if needed.
  const onReferenceAction = useCallback(
    (action: ReferenceAction) => {
      open(action.path);
      setRequest((r) => ({ path: action.path, seq: (r?.seq ?? 0) + 1, action }));
    },
    [open],
  );
  // Without an open file the palette stays, with the hint to open a workflow or pipeline.
  const onRuns = active === runsTab;
  // The files of the project, for the links of documents (E17).
  const files = useMemo(() => filesOf(tree), [tree]);
  const allFiles = useMemo(() => [...files].sort(), [files]);
  // Building blocks are found by name in the files of the project (ADR 0032), also where the tree is not at hand.
  useEffect(() => setProjectFiles(files), [files]);
  const runFiles = useMemo(() => [...files].filter((p) => blockKindOf(p) === "workflow" || blockKindOf(p) === "pipeline").sort(), [files]);
  // The editor starts with the remembered tabs (E35).
  const { notReopened, dismiss: dismissNotReopened, recent, restored } = useTabMemory({
    tree,
    ready: projectLoaded,
    dir: project?.dir ?? null,
    files,
    openFirst: props.openFirst,
    tabs,
    active,
    views,
    open,
    restore: tabActions.restore,
  });
  // The panel follows the path of the active tab, also while its file loads; until the
  // remembered tabs are back, it keeps a quiet place (E36); without the files of the
  // project they do not come back.
  const side = sidePanelOf(restored || treeError ? active : undefined, onRuns, paletteTarget, reference);
  const sidePanel = side.panel;

  return (
    <SearchContext.Provider value={search}>
    <PanelsContext.Provider value={panels}>
    <div className="grid h-full grid-rows-[48px_1fr_24px]">
      <Header project={project} theme={theme} onTheme={setTheme} running={running} runsOpen={onRuns} onRuns={() => open(runsTab)} shortcutsOpen={shortcutsOpen} onShortcuts={() => setShortcutsOpen((o) => !o)} layout={<LayoutSwitches panels={panels} active={onRuns ? null : active} />} />
      {shortcutsOpen && <ShortcutsDialog onClose={() => setShortcutsOpen(false)} />}
      <div className="grid min-h-0" style={{ gridTemplateColumns: `${panels.sidebar ? widths.sidebar.value : 0}px 1fr` }}>
        {/* A hidden sidebar stays mounted: the explorer keeps its open folders. */}
        <aside ref={sidebar} className={(panels.sidebar ? "flex" : "hidden") + " relative min-h-0 flex-col border-r border-sidebar-border bg-sidebar text-sidebar-foreground"}>
          <ResizeHandle
            label="Resize sidebar"
            orientation="vertical"
            value={widths.sidebar.value}
            min={widths.sidebar.min}
            max={widths.sidebar.max}
            onSize={widths.sidebar.set}
            className="inset-y-0 -right-0.75 w-1.5"
          />
          <div
            ref={explorer}
            data-testid="explorer-pane"
            className="flex min-h-30 flex-col"
            style={sidePanel ? { flex: "0 1 auto", height: explorerHeight ?? undefined } : { flex: "1 1 auto" }}
          >
            <Explorer
              tree={tree}
              error={treeError}
              selected={onRuns ? null : active}
              onOpen={open}
              onReload={loadTree}
              search={{ quickOpen, searchOpen: search.open, onQuickOpen: () => setQuickOpen((o) => !o), onSearch: () => (search.open ? search.close() : search.show()) }}
              reveal={reveal}
              create={createRequest}
              marks={secretsMissing > 0 ? new Map([["project.yaml", { text: `⚠ ${secretsMissing}`, title: "Secrets missing for an environment" }]]) : undefined}
              changes={{
                projectDir: project?.dir ?? null,
                isDirty: (path) => dirty.has(path),
                onCreated: open,
                onTemplate: (created) => {
                  setRecipe(created);
                  setCreatedToast(created);
                },
                // Tabs of a renamed file or of the files of a renamed folder follow (E11).
                onRenamed: tabActions.renamed,
                onChanged: (paths) => setReloads((r) => Object.fromEntries([...Object.entries(r), ...paths.map((p) => [p, (r[p] ?? 0) + 1])])),
                onDeleted: tabActions.deleted,
              }}
            />
          </div>
          {sidePanel && <Splitter container={sidebar} explorer={explorer} height={explorerHeight} onHeight={setExplorerHeight} />}
          {sidePanel && (
            <ErrorBoundary key={sidePanel} fallback={(error, retry) => <PanelError error={error} onRetry={retry} />}>
              {sidePanel === "pending" && <section aria-label="Loading" aria-busy="true" className="flex min-h-40 flex-1 flex-col border-t border-sidebar-border" />}
              {sidePanel === "palette" && <Palette target={side.palette} />}
              {sidePanel === "reference" &&
                (side.reference ? (
                  <ReferencePanel target={side.reference} variables={variables} onAction={onReferenceAction} />
                ) : (
                  <section aria-label="Reference" aria-busy="true" className="flex min-h-40 flex-1 flex-col border-t border-sidebar-border" />
                ))}
            </ErrorBoundary>
          )}
        </aside>
        <PropertiesWidth.Provider value={{ width: widths.properties, onOpen: widths.setPropertiesOpen }}>
        <main className="relative col-start-2 flex min-h-0 min-w-0 flex-col bg-background">
          {quickOpen && <QuickOpen files={allFiles} recent={recent} tabs={tabs} dirty={dirty} onOpen={open} onClose={() => setQuickOpen(false)} />}
          {state === "disconnected" && (
            <div
              role="alert"
              className="flex shrink-0 items-center gap-3 border-b border-border bg-warning-soft px-4 py-2 text-warning"
            >
              <strong>⚠ Connection to the Runnel server lost.</strong>
              <span className="text-muted-foreground">
                Reconnecting… Is <code>runnel serve</code> still running?
              </span>
            </div>
          )}
          <div className="flex min-h-0 flex-1">
          <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
          {active ? (
            <>
              <Tabs
                paths={tabs}
                active={active}
                origins={origins}
                dirty={dirty}
                onSelect={setActive}
                onClose={(path) => closeMany([path])}
                onCloseMany={closeMany}
                onCopyPath={(path) => void navigator.clipboard?.writeText(project?.dir ? fullPath(project.dir, path) : path)}
                onReveal={(path) => {
                  panels.showSidebar();
                  setReveal((r) => ({ path, seq: (r?.seq ?? 0) + 1 }));
                }}
                onMaximize={panels.toggleMaximize}
                onMove={tabActions.move}
                onDragging={setDragging}
              />
              <TabContents
                tabs={tabs}
                active={active}
                epoch={epoch}
                runsKey={runsKey}
                runFiles={runFiles}
                triggers={triggers?.triggers ?? []}
                project={project}
                files={files}
                views={views}
                reloads={reloads}
                request={request}
                showRun={showRun}
                showCall={showCall}
                showStep={showStep}
                origins={origins}
                runsRequest={runsRequest}
                variables={variables}
                secretsMissing={secretsMissing}
                secretProblemsOf={secretProblemsOf}
                onOpen={open}
                onOpenRun={(path, id) => {
                  open(path);
                  setShowRun((r) => ({ path, id, seq: (r?.seq ?? 0) + 1 }));
                }}
                onRunsOf={(filter, select) => {
                  open(runsTab);
                  setRunsRequest((r) => ({ filter, select, seq: (r?.seq ?? 0) + 1 }));
                }}
                onSummary={setSummary}
                onRun={setRun}
                onPalette={setPaletteTarget}
                onReference={setReference}
                onReloadExplorer={loadTree}
                onDirty={onDirty}
                onRegister={onRegister}
                onView={onView}
              />
            </>
          ) : (
            <NoFile empty={!!tree && runFiles.length === 0} onCreate={requestCreate} />
          )}
          {createdToast && <CreatedToast created={createdToast} />}
          </div>
          {recipe && <RecipePanel created={recipe} onOpen={open} onClose={() => setRecipe(null)} />}
          </div>
          <SearchBottomPanel />
        </main>
        </PropertiesWidth.Provider>
      </div>
      <StatusBar
        connection={state}
        version={version}
        summary={active ? summary : null}
        dirty={active !== null && dirty.has(active)}
        run={active && !onRuns ? run : null}
        dragging={dragging}
        notReopened={notReopened}
        onDismissNote={dismissNotReopened}
        onRestore={panels.maximized ? panels.toggleMaximize : null}
      />
      {secretActions.element}
      {closing && (
        <SaveChanges
          path={closing}
          onCancel={cancelClosing}
          onDiscard={() => {
            closeNow([closing]);
            nextClosing();
          }}
          onSave={async () => {
            const path = closing;
            nextClosing();
            if (await handles.current.get(path)?.save()) closeNow([path]);
            else setActive(path); // the file says why, e.g. that it was changed elsewhere
          }}
        />
      )}
    </div>
    </PanelsContext.Provider>
    </SearchContext.Provider>
  );
}

import { blockName } from "../../files";
import { pluginFile } from "../../plugins";
import { RunInfoBar } from "../RunInfoBar";
import { CallBar } from "./CallBar";
import { MappingBar } from "./MappingBar";
import { OriginBar } from "./OriginBar";
import { EditError, FileBar } from "./FileBar";
import { FileBarButtons } from "./FileBarButtons";
import { FileBottomPanel } from "./FileBottomPanel";
import { PluginBlockNotice } from "./notices";
import type { FileViewParts } from "./parts";
import { ToastMessage } from "./ToastMessage";

/** Above the content of a file view: the file bar, an error of the last edit and the notices of a plugin, a run or a call. */
export function FileHeader({ fv }: { fv: FileViewParts }) {
  const { props, traits, file, graph, validation, runs } = fv;
  const { path } = props;
  const { isGraph, isAction, blockPlugin, editsText } = traits;
  const view = fv.views.view;
  const run = runs.run;
  return (
    <>
      <FileBar
        path={path}
        projectDir={props.projectDir}
        typeName={isAction && graph ? fv.typeName : undefined}
        readOnly={blockPlugin ? `A composite action of plugin ${blockPlugin}: a change would take the approval of the plugin back` : undefined}
        editsText={editsText}
        validation={validation}
        variableWarning={props.variableWarning}
        // While the file is checked for the first time, also on the canvas (mockup E39).
        checking={editsText && ((view === "yaml" && (file.typing || fv.checking)) || (isGraph && !graph && !validation))}
        openProblems={editsText ? () => fv.setBottomTab("problems") : undefined}
      >
        <FileBarButtons fv={fv} />
      </FileBar>
      {file.editError && <EditError message={file.editError} onDismiss={() => file.setEditError(null)} />}
      {blockPlugin && <PluginBlockNotice plugin={blockPlugin} version={fv.plugin.pluginInfo?.version} onOpenPlugin={() => props.onOpenFile?.(pluginFile(blockPlugin))} />}
      {isGraph && props.origin && !run?.history?.mapping && <OriginBar path={path} origin={props.origin} />}
      {isGraph && run?.history?.mapping && <MappingBar run={run} onOpenRuns={(p) => props.onRunsOf?.(p)} onClose={runs.hideRun} />}
      {isGraph && run?.history && !run.history.mapping && (
        <RunInfoBar
          run={run}
          path={path}
          changes={runs.changes}
          onOpenRun={(id) => void runs.openHistoryRun(id)}
          onRunsOf={() => props.onRunsOf?.(path)}
          onHide={runs.hideRun}
        />
      )}
      {isAction && view === "canvas" && <CallBar call={fv.call} onOpenRuns={(w) => props.onRunsOf?.(w)} />}
    </>
  );
}

/** Below the content of a file view: the panel with problems, log, data and tests, and the message of the last change. */
export function FileBottom({ fv }: { fv: FileViewParts }) {
  const { props, traits, file, graph, previews, toast } = fv;
  const { path } = props;
  const { isGraph, isAction, graphKind } = traits;
  return (
    <>
      {traits.editsText && file.doc && (graph || fv.validation) && (
        <FileBottomPanel
          workflow={graph ?? null}
          defaultJoin={props.project?.defaultJoin}
          pipeline={graphKind === "pipeline"}
          log={isGraph && !isAction}
          graphKind={isAction ? null : graphKind}
          preview={previews.preview}
          setPreview={previews.setPreview}
          startPreview={previews.startPreview}
          endPreview={previews.endPreview}
          runs={fv.runs}
          call={isAction ? { state: fv.call, type: fv.typeName } : null}
          onOpenCall={fv.openInner}
          onShowInLog={fv.showInLog}
          onOpenRuns={() => props.onRunsOf?.(path)}
          testTarget={!isAction && graphKind ? { kind: graphKind, name: blockName(path) } : null}
          onOpenFile={(p) => props.onOpenFile?.(p)}
          onReloadExplorer={props.onReloadExplorer}
          problems={fv.bottomProblems}
          tab={fv.bottomTab}
          onTab={fv.setBottomTab}
          onOpen={fv.views.openProblem}
          onOpenPlugin={(name) => props.onOpenFile?.(pluginFile(name))}
          run={fv.runs.run}
          logFocus={fv.logFocus}
          onSelectAction={(id) => {
            fv.setSelection({ actions: [id], links: [] });
            fv.setPanel(true);
          }}
        />
      )}
      {toast && (
        <ToastMessage
          toast={toast}
          onUndo={() => {
            file.doUndo();
            fv.setToast(null);
          }}
        />
      )}
    </>
  );
}

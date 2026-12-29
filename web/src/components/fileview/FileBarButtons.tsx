import { blockName } from "../../files";
import { reloadPlugin, untrustPlugin } from "../../plugins";
import { TestButton } from "../ConnectionForm";
import { PluginActions } from "../PluginView";
import { RunStateBadge } from "../RunStateChoice";
import { ViewSwitch } from "./controls";
import { EditButtons, RunButton, RunButtons, runBlocked, runTarget } from "./FileBar";
import type { FileViewParts } from "./parts";
import { keyHint } from "../../shortcuts";

/** The buttons of the file bar: run, test, the plugin, undo, redo, save and the switch of the views. */
export function FileBarButtons({ fv }: { fv: FileViewParts }) {
  const { traits, file, views, runs, test } = fv;
  const { path } = fv.props;
  const { graphKind, isAction } = traits;
  const blocked = graphKind ? runBlocked(graphKind, fv.validation, !!fv.graph) : null;
  return (
    <>
      {graphKind && !isAction && (
        <>
          <RunStateBadge state={runs.runState} onClick={() => !blocked && void runs.requestRun(true)} />
          <RunButtons running={runs.running} blocked={blocked} onRun={runs.requestRun} onCancel={() => void runs.cancelRun()} />
        </>
      )}
      {traits.isConnection && <TestButton name={blockName(path)} type={fv.connectionType} onResult={fv.setTestResult} />}
      {traits.isPlugin && <PluginButtons fv={fv} />}
      {traits.isTrigger && (
        <RunButton
          title={`Run (${keyHint("run")}) · ${file.dirty ? "starts the target of the saved trigger, with its environment and parameters" : "starts the target with the environment and parameters of the trigger"}`}
          onRun={() => runTarget(path, fv.setToast)}
        />
      )}
      {traits.isTest && (
        <RunButton
          title={test.running ? "The test is running" : `Run (${keyHint("run")}) · ${file.dirty ? "saves the file and runs the test" : "runs the test"}`}
          running={test.running}
          onRun={() => void test.run()}
        />
      )}
      {traits.editsText && !traits.readOnly && (
        <EditButtons canUndo={file.canUndo} canRedo={file.canRedo} dirty={file.dirty} onUndo={file.doUndo} onRedo={file.doRedo} onSave={() => void file.save()} />
      )}
      {traits.isDoc && <ViewSwitch view={views.view} onView={views.switchView} document />}
      {traits.isTest && <ViewSwitch view={views.view} onView={views.switchView} test />}
      {traits.isForm && <ViewSwitch view={views.view} onView={views.switchView} form overview={traits.isPlugin} />}
      {traits.isGraph && <ViewSwitch view={views.view} onView={views.switchView} pipeline={graphKind === "pipeline"} notAGraph={!!fv.validation && !fv.graph} />}
    </>
  );
}

function PluginButtons({ fv }: { fv: FileViewParts }) {
  const { plugin } = fv;
  const info = plugin.pluginInfo;
  if (!info) return null;
  return (
    <PluginActions
      info={info}
      canTrust={plugin.plugins.info?.canTrust ?? true}
      onTrust={() => plugin.setTrusting("dialog")}
      onUntrust={() => void plugin.pluginAction(() => untrustPlugin(info.name), "Could not remove the approval")}
      onRetry={() => void plugin.pluginAction(() => reloadPlugin(info.name), "Could not check the plugin again")}
    />
  );
}

import { pluginFile } from "../../plugins";
import { loadRunSettings } from "../../run";
import { RunEnvironment } from "../../state";
import { TryContext } from "../../tryit";
import { HelpPanel } from "../HelpPanel";
import { PropertiesPanel } from "../PropertiesPanel";
import type { FileViewParts } from "./parts";

/** The panel on the right of a graph or connection: the help (F1) or the properties of the selection (mockup E30). */
export function FileSide({ fv }: { fv: FileViewParts }) {
  const { help, setHelp } = fv.help;
  const { graph, traits, selection } = fv;
  if (help && (graph || traits.isConnection)) {
    // "Show <id> in YAML" only while the help is that of the selected step (decision for mockup E15c).
    const selected = selection.actions.length === 1 ? selection.actions[0] : undefined;
    const step = help.step && help.kind === traits.graphKind && selected === help.step && graph?.actions?.find((a) => a.id === help.step)?.type === help.type ? help.step : undefined;
    return (
      <HelpPanel
        target={{ ...help, step }}
        onOpen={(type, kind) => setHelp((h) => ({ type, kind, back: h?.back ?? false, step: h?.step }))}
        onClose={() => setHelp(null)}
        onShowInYAML={fv.views.stepInYAML}
      />
    );
  }
  if (!graph || !traits.isGraph || fv.views.view !== "canvas" || !fv.panel) return null;
  return (
    <TryContext.Provider value={fv.runs.trySource}>
      <RunEnvironment.Provider value={loadRunSettings(fv.props.path)?.environment || fv.props.project?.defaultEnvironment || ""}>
        <Properties fv={fv} />
      </RunEnvironment.Provider>
    </TryContext.Provider>
  );
}

function Properties({ fv }: { fv: FileViewParts }) {
  const { graph, traits, edits, runs, inner, previews } = fv;
  const { path, onOpenFile } = fv.props;
  const { graphKind, blockPlugin } = traits;
  const info = fv.plugin.pluginInfo;
  if (!graph) return null;
  const pipeline = graphKind === "pipeline";
  return (
    <PropertiesPanel
      workflow={graph}
      head={fv.validation?.action}
      path={path}
      origin={fv.props.origin}
      plugin={blockPlugin ? { name: blockPlugin, type: fv.typeName, uses: info ? info.uses.filter((u) => u.kind === "action" && u.type === fv.typeName) : null } : undefined}
      defaultJoin={fv.props.project?.defaultJoin}
      onOpenPlugin={(name) => onOpenFile?.(pluginFile(name))}
      schemas={fv.validation?.schemas}
      selected={fv.selection}
      problems={fv.validation?.problems ?? []}
      focus={fv.focusField}
      run={inner ? null : runs.shownRun}
      links={inner ? null : runs.linkResults}
      innerOf={fv.call.view?.chain.at(-1)?.action}
      onShowLink={runs.showLink}
      onShowInLog={fv.showInLog}
      onShowData={graphKind === "workflow" && !traits.isAction ? runs.showData : undefined}
      onSet={edits.onSet}
      onSetNote={(index, fields) => void fv.notes.setNote(index, fields)}
      onSetWorkflow={edits.onSetWorkflow}
      onSetMap={edits.onSetMap}
      onSetList={edits.onSetList}
      onHelp={(id) => {
        const type = graph.actions?.find((a) => a.id === id)?.type;
        if (type && graphKind) fv.help.setHelp({ type, kind: graphKind, back: true, step: id });
      }}
      onSetTexts={edits.onSetTexts}
      onEntry={(e) => void edits.onEntry(e)}
      onLinkChange={edits.onLinkChange}
      onLinkOutput={edits.onLinkOutput}
      onDeleteLink={(index) => void edits.onDelete([], [index], [])}
      onRename={(from, to) => {
        fv.renamedTo.current = to;
        fv.setSelection({ actions: [to], links: [] });
        edits.onRename(from, to);
      }}
      onHide={() => fv.setPanel(false)}
      onErrorChoices={fv.onErrorChoices}
      onDetectFields={pipeline ? fv.setDetecting : undefined}
      onPreview={pipeline ? (id) => void previews.startPreview(id, previews.preview?.limit) : undefined}
    />
  );
}

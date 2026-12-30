import { isYAML } from "../../files";
import { previewRun } from "../../preview";
import { CodeView } from "../CodeView";
import { ConnectionForm } from "../ConnectionForm";
import { Canvas, MarkdownView, SettingsForm, YamlEditor } from "../lazy";
import { PluginView } from "../PluginView";
import { reloadPlugin } from "../../plugins";
import { TestView } from "../TestView";
import { TriggerForm } from "../TriggerForm";
import { NotAGraph } from "./notices";
import type { FileViewParts } from "./parts";
import { noFiles } from "./types";

/** The content of a file view: a form, the overview of a plugin, a test, a document, the text or the canvas. */
export function FileContent({ fv }: { fv: FileViewParts }) {
  const { file, views } = fv;
  const doc = file.doc;
  if (!doc) return <div className="flex-1" aria-busy="true" />;
  if (views.view === "canvas") {
    const form = FileForm({ fv, text: doc.text });
    if (form) return form;
  }
  if (views.view === "yaml") return <FileText fv={fv} text={doc.text} />;
  if (fv.graph) return <FileCanvas fv={fv} />;
  if (fv.validation) return <NotAGraph path={fv.props.path} kind={fv.traits.graphKind ?? "workflow"} validation={fv.validation} onShowYAML={views.showInYAML} />;
  return <div className="runnel-canvas flex-1" aria-busy="true" />;
}

/** The "canvas" of a file that is no graph: its form, the overview of its plugin, the test or the preview of the document. */
function FileForm({ fv, text }: { fv: FileViewParts; text: string }) {
  const { props, traits, file, plugin } = fv;
  const { path } = props;
  const problems = fv.validation?.problems ?? [];
  const openFile = (p: string) => props.onOpenFile?.(p);
  const info = plugin.pluginInfo;
  if (traits.isConnection) {
    return (
      <ConnectionForm
        path={path}
        text={text}
        problems={problems}
        result={fv.testResult}
        onHelp={(type) => fv.help.setHelp({ type, kind: "connection", back: false })}
        runEdit={file.runEdit}
        onError={file.setEditError}
      />
    );
  }
  if (traits.isPlugin) {
    return (
      <PluginView
        info={info}
        error={plugin.plugins.error?.message ?? null}
        serviceApprovals={plugin.plugins.data?.serviceApprovals ?? false}
        canTrust={plugin.plugins.data?.canTrust ?? true}
        onTrust={() => plugin.setTrusting("dialog")}
        onRetry={() => info && void plugin.pluginAction(() => reloadPlugin(info.name), "Could not check the plugin again")}
        onOpenFile={openFile}
      />
    );
  }
  if (traits.isTrigger) {
    return (
      <TriggerForm
        path={path}
        text={text}
        saved={!file.dirty}
        problems={problems}
        files={props.files ?? noFiles}
        onText={(next) => file.setText(next, "push")}
        runEdit={file.runEdit}
        onError={file.setEditError}
        onOpenFile={props.onOpenFile}
        onShowRun={props.onShowRun}
      />
    );
  }
  if (traits.settingsKind) {
    return (
      <SettingsForm
        kind={traits.settingsKind}
        path={path}
        text={text}
        saved={!file.dirty}
        projectDir={props.projectDir}
        problems={problems}
        workflows={fv.onErrorChoices.workflows}
        runEdit={file.runEdit}
        onError={file.setEditError}
      />
    );
  }
  if (traits.isTest) {
    const { test } = fv;
    return (
      <TestView
        path={path}
        text={text}
        result={test.result}
        running={test.running}
        focusLine={fv.views.focusLine}
        onRun={() => void test.run()}
        onAccept={() => void test.startAccept()}
        onOpenFile={openFile}
        onShowInYAML={fv.views.showInYAML}
      />
    );
  }
  if (traits.isDoc) return <MarkdownView text={text} path={path} files={props.files ?? noFiles} onOpen={openFile} />;
  return null;
}

/** The text of the file: the editor, or read only for files Runnel does not edit and composite actions of a plugin. */
function FileText({ fv, text }: { fv: FileViewParts; text: string }) {
  const { traits, file, views } = fv;
  if (!traits.editsText || traits.readOnly) return <CodeView text={text} yaml={isYAML(fv.props.path)} focusLine={views.focusLine} />;
  return (
    <YamlEditor
      text={text}
      markdown={traits.isDoc}
      problems={fv.validation?.problems ?? []}
      focus={views.yamlFocus}
      assist={traits.isDoc ? undefined : fv.assist}
      onChange={(next) => file.setText(next, "push")}
      onPending={file.onPending}
      onUndo={file.doUndo}
      onRedo={file.doRedo}
      registerFlush={(f) => (file.flushTyping.current = f)}
      onCursor={(line, column, selected) => {
        views.cursorLine.current = line;
        views.setCursor(`Ln ${line}, Col ${column}` + (selected > 0 ? ` (${selected} selected)` : ""));
      }}
    />
  );
}

/** The canvas of a workflow, pipeline or composite action: editable, with the run, the preview or a call shown on it. */
function FileCanvas({ fv }: { fv: FileViewParts }) {
  const { graph, edits, notes, runs, call, inner } = fv;
  const { preview, endPreview } = fv.previews;
  if (!graph) return null;
  const on = <T,>(f: T) => (fv.editable ? f : undefined);
  return (
    <Canvas
      workflow={graph}
      path={fv.props.path}
      defaultJoin={fv.props.project?.defaultJoin}
      problems={fv.validation?.problems ?? []}
      onShowInYAML={fv.views.showInYAML}
      onMove={on(notes.move)}
      onDelete={on((ids, links, ns) => void notes.remove(ids, links, ns))}
      onAddNote={on(notes.addNote)}
      onSetNote={on(notes.setNote)}
      onEditNote={fv.showNoteText}
      onAdd={on(edits.onAdd)}
      onRename={on(edits.onRename)}
      onConnect={on(edits.onConnect)}
      onInsert={on((a, l, p) => void edits.onInsert(a, l, p))}
      onLinkKind={on(edits.onLinkKind)}
      onLinkOutput={on(edits.onLinkOutput)}
      onClipboard={on((op, ids, ns) => void notes.copy(ids, op === "cut", ns))}
      onExtract={fv.traits.graphKind === "workflow" && !fv.traits.isAction ? on(fv.setExtracting) : undefined}
      onPaste={on(edits.pasteFromMenu)}
      canPaste={edits.canPaste}
      pointer={edits.pointer}
      renaming={edits.renaming}
      onRenaming={edits.setRenaming}
      onSelect={fv.onSelect}
      selection={fv.selection}
      problemsInPanel={fv.panel && fv.views.view === "canvas"}
      run={inner ? call.run : preview?.result ? previewRun(preview.result, graph, preview.upTo) : runs.shownRun}
      stepData={inner ? call.stepData : preview ? undefined : runs.stepData}
      onShowData={inner ? call.showData : runs.showData}
      links={inner ? call.linkResults : preview ? null : runs.linkResults}
      card={runs.cardRequest}
      onOpenExpression={on(fv.openExpression)}
      preview={preview ? { upTo: preview.upTo, limit: preview.limit, onClose: endPreview } : null}
    />
  );
}

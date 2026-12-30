import { reload } from "../../load";
import { loadRunSettings, saveRunSettings } from "../../run";
import { AcceptDialog } from "../AcceptDialog";
import { DetectFieldsDialog } from "../DetectFieldsDialog";
import { ExtractDialog } from "../ExtractDialog";
import { TrustDialog } from "../PluginView";
import { RunDialog } from "../RunDialog";
import { ConflictDialog, UnsavedDialog } from "./FileDialogs";
import type { FileViewParts } from "./parts";

/** The dialogs of a file view: detect fields, run, unsaved changes, approve a plugin, accept a test, extract, conflict. */
export function FileViewDialogs({ fv }: { fv: FileViewParts }) {
  const { props, file, runs, plugin, test } = fv;
  const { path } = props;
  const info = plugin.pluginInfo;
  return (
    <>
      <Detect fv={fv} />
      {runs.runDialog && (
        <RunDialog
          path={path}
          project={props.project}
          parameters={fv.graph?.parameters ?? []}
          usesState={!!fv.validation?.usesState}
          initial={loadRunSettings(path)}
          onCancel={() => runs.setRunDialog(false)}
          onRun={(settings) => {
            runs.setRunDialog(false);
            saveRunSettings(path, settings);
            void runs.doRun(settings);
          }}
        />
      )}
      <Unsaved fv={fv} />
      {plugin.trusting && info && (
        <TrustDialog p={info} projectDir={props.projectDir ?? undefined} busy={plugin.trusting === "busy"} onTrust={() => void plugin.trust()} onCancel={() => plugin.setTrusting(null)} />
      )}
      {test.accept && (
        <AcceptDialog
          state={test.accept}
          workflow={test.result?.target?.kind === "workflow"}
          onCancel={test.cancelAccept}
          onAccept={(again) => void test.confirmAccept(again)}
        />
      )}
      <Extract fv={fv} />
      {file.conflict && (
        <ConflictDialog
          path={path}
          onCancel={() => file.setConflict(false)}
          onReload={() => {
            file.setConflict(false);
            file.load(true); // discards the unsaved changes on purpose
          }}
          onOverwrite={() => void file.save(true)}
        />
      )}
    </>
  );
}

/** The path of an input as written, if it has variables (shown in "Detect fields"). */
function rawPathOf(v: unknown): string | undefined {
  return typeof v === "string" && v.includes("${") ? v : undefined;
}

function Detect({ fv }: { fv: FileViewParts }) {
  const { detecting, setDetecting } = fv;
  const doc = fv.file.doc;
  if (!detecting || !doc) return null;
  return (
    <DetectFieldsDialog
      path={fv.props.path}
      content={doc.text}
      transform={detecting}
      rawPath={rawPathOf(fv.graph?.actions?.find((a) => a.id === detecting)?.with?.path)}
      onCancel={() => setDetecting(null)}
      onWrite={(fields) => {
        setDetecting(null);
        void fv.edits.onWriteFields(detecting, fields);
      }}
    />
  );
}

function Unsaved({ fv }: { fv: FileViewParts }) {
  const { runs } = fv;
  const ask = runs.unsavedAsk;
  if (!ask) return null;
  return (
    <UnsavedDialog
      path={fv.props.path}
      onCancel={() => runs.setUnsavedAsk(null)}
      onRunSaved={() => {
        runs.setUnsavedAsk(null);
        runs.proceedRun(ask.dialog);
      }}
      onSaveAndRun={async () => {
        runs.setUnsavedAsk(null);
        if (await fv.file.save()) runs.proceedRun(ask.dialog);
      }}
    />
  );
}

function Extract({ fv }: { fv: FileViewParts }) {
  const { extracting, setExtracting, setSelection, props } = fv;
  const doc = fv.file.doc;
  if (!extracting || !doc) return null;
  return (
    <ExtractDialog
      key={extracting.ids.join(",")}
      path={props.path}
      content={doc.text}
      etag={doc.etag}
      ids={extracting.ids}
      notes={extracting.notes}
      actionIds={(fv.graph?.actions ?? []).map((a) => a.id)}
      folders={actionFolders(props.files)}
      onCancel={() => setExtracting(null)}
      onSelect={(ids) => {
        setSelection({ actions: ids, links: [], notes: extracting.notes });
        setExtracting({ ids, notes: extracting.notes });
      }}
      onSaved={(res, step) => {
        setExtracting(null);
        fv.file.load(true);
        reload("tree", "catalog");
        setSelection({ actions: [], links: [] });
        fv.setToast({
          text: `Created ${res.file} and put ${step} in place of ${extracting.ids.length} ${extracting.ids.length === 1 ? "action" : "actions"}`,
          detail: "both files are saved",
          status: "ok",
          open: { label: "Open building block", path: res.file },
        });
      }}
    />
  );
}

/** The folders the new file of a building block can go into: actions first, then those with composite actions (E45). */
function actionFolders(files?: Set<string>): string[] {
  const folders = new Set(["actions"]);
  for (const f of files ?? []) if (f.endsWith(".action.yaml") && f.includes("/")) folders.add(f.slice(0, f.lastIndexOf("/")));
  return [...folders];
}

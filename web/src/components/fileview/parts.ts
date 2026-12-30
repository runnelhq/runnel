import type { Dispatch, MutableRefObject, SetStateAction } from "react";
import type { ProjectInfo } from "../../api";
import type { CallView } from "../../calls";
import type { MappingOf, RunView } from "../../run";
import type { CallRef } from "../../stepdata";
import type { Problem, Workflow } from "../../workflow";
import type { BottomTab } from "../BottomPanel";
import type { Selection } from "../Canvas";
import type { TestResult } from "../ConnectionForm";
import type { PaletteTarget } from "../Palette";
import type { OnErrorChoices } from "../properties/types";
import type { ReferenceAction, ReferenceTarget } from "../ReferencePanel";
import type { MappingOrigin } from "../../mapping";
import type { FileTraits } from "./fileKind";
import type { Toast, FileHandle, View } from "./types";
import type { useCallView } from "./useCallView";
import type { useCanvasEdits } from "./useCanvasEdits";
import type { useDocument, useValidation } from "./useDocument";
import type { useNotes } from "./useNotes";
import type { useFileRun } from "./useFileRun";
import type { usePluginFile } from "./usePluginFile";
import type { usePreview } from "./usePreview";
import type { useReference } from "./useReference";
import type { useHelp } from "./useShortcuts";
import type { useTestFile } from "./useTestFile";
import type { useViews } from "./useViews";

export interface FileViewProps {
  path: string;
  active: boolean;
  projectDir: string | null;
  project: ProjectInfo | null;
  /** The run of this file to show in the status bar (only called while the tab is active). */
  onRun: (run: RunView | null) => void;
  onSummary: (summary: string | null) => void;
  onPalette: (target: PaletteTarget | null) => void;
  onDirty: (path: string, dirty: boolean) => void;
  onRegister: (path: string, handle: FileHandle | null) => void;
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
  showRun?: { id: string; seq: number; mapping?: MappingOf } | null;
  /** A call of this composite action in a run to show on its canvas (mockup E44a, state inner); seq changes with every request. */
  showCall?: (CallView & { seq: number }) | null;
  /** A transform to select once the canvas has it, e.g. the mapping this pipeline was opened from; seq changes with every request. */
  showStep?: { id: string; seq: number } | null;
  /** The mapping this pipeline was opened from (mockup S56b, state open): a bar leads back to it. */
  origin?: MappingOrigin | null;
  /** Opens the list of runs filtered by this file. */
  onRunsOf?: (path: string) => void;
  /** Shows a run in the list of runs, e.g. the run whose end started an after trigger (S74d). */
  onShowRun?: (id: string) => void;
  /** The remembered view of the tab (mockup E35), and where changes of the view go. */
  initialView?: View;
  onView?: (path: string, view: View) => void;
}

type Setter<T> = Dispatch<SetStateAction<T>>;

/**
 * The state of a file view that its parts (content, panels, dialogs) render from: the hooks
 * run in FileView, the parts only show what they hold.
 */
export interface FileViewParts {
  props: FileViewProps;
  traits: FileTraits;
  file: ReturnType<typeof useDocument>;
  validation: ReturnType<typeof useValidation>["validation"];
  graph: Workflow | undefined;
  views: ReturnType<typeof useViews>;
  edits: ReturnType<typeof useCanvasEdits>;
  notes: ReturnType<typeof useNotes>;
  /** Shows the text of the selected note in the properties. */
  showNoteText: () => void;
  runs: ReturnType<typeof useFileRun>;
  call: ReturnType<typeof useCallView>;
  previews: ReturnType<typeof usePreview>;
  plugin: ReturnType<typeof usePluginFile>;
  test: ReturnType<typeof useTestFile>;
  help: ReturnType<typeof useHelp>;
  assist: ReturnType<typeof useReference>;
  /** The type of a composite action: project.<name> or <namespace>.<name> of its plugin. */
  typeName: string;
  /** The type of a connection file, for F1 in its form and the tooltip of Test connection (mockup E15f). */
  connectionType: string;
  /** The graph can be changed: shown, valid and not read only. */
  editable: boolean;
  /** The canvas shows the data of a call of this composite action (mockup E44a, state inner). */
  inner: boolean;
  selection: Selection;
  setSelection: Setter<Selection>;
  panel: boolean;
  setPanel: (open: boolean) => void;
  onErrorChoices: OnErrorChoices;
  testResult: TestResult | null;
  setTestResult: Setter<TestResult | null>;
  toast: Toast | null;
  setToast: Setter<Toast | null>;
  focusField: { key: string; seq: number; expand?: boolean } | null;
  extracting: { ids: string[]; notes: number[] } | null;
  setExtracting: Setter<FileViewParts["extracting"]>;
  detecting: string | null;
  setDetecting: Setter<string | null>;
  bottomTab: BottomTab | null;
  setBottomTab: Setter<BottomTab | null>;
  /** The problems of the panel below: those of the file and the secrets a run needs without a value (E32c2). */
  bottomProblems: Problem[];
  /** A step whose lines the log shows; seq changes with every request. */
  logFocus: { actionId: string; seq: number } | null;
  /** The file is being checked (mockup E39). */
  checking: boolean;
  /** While a rename from the panel is on its way, the canvas briefly has no selection; the new id. */
  renamedTo: MutableRefObject<string | null>;
  onSelect: (next: Selection) => void;
  showInLog: (actionId: string) => void;
  openInner: (chain: CallRef[], actionId: string, type: string, n: number, entry: number) => void;
  openExpression: (index: number) => void;
}

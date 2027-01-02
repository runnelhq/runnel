import type { ExecutorOutput, MappingOrigin } from "../../mapping";
import { createContext } from "react";
import type { Selection } from "../Canvas";
import type { LinkResults } from "../../links";
import type { RunView } from "../../run";
import type { CompositeAction, EntryEdit, KeyValue, NoteFields, Problem, TransformSchemas, Workflow } from "../../workflow";
import type { SettableKind } from "../LinkKinds";
import type { Block } from "../../files";

/** A value written to a field; null removes the field from the file. */
export type FieldValue = string | number | boolean | null;

export interface PropertiesProps {
  workflow: Workflow;
  /** A composite action (E44b2b1): its head is shown when nothing is selected; workflow is its content. */
  head?: CompositeAction;
  /** The open file, e.g. to list what calls a composite action ("Used by"). */
  path?: string;
  /** The mapping this pipeline was opened from: its fields are shown first at core.from-result (mockup S56b, state open). */
  origin?: MappingOrigin | null;
  /**
   * A composite action of a plugin (S129c, mockup E44a state plugin): the file is read only;
   * type is its type, uses the steps of the project with it (null while not known).
   */
  plugin?: { name: string; type: string; uses: { file: string; id: string }[] | null };
  /** Workflows: settings.defaultJoin of project.yaml, the join of actions without one (mockup E26). */
  defaultJoin?: string;
  /** Opens the overview of a plugin (S52b2), e.g. from the message of a step whose plugin cannot be used. */
  onOpenPlugin?: (name: string) => void;
  /** The selected actions and links. */
  selected: Selection;
  problems: Problem[];
  /** A field to show and focus (data-field key); seq changes with every request; expand opens the expression editor. */
  focus?: { key: string; seq: number; expand?: boolean } | null;
  /** Sets a field of an action, e.g. "with.message" or "retry.attempts". */
  onSet: (id: string, field: string, value: FieldValue) => void;
  /** Changes the selected note (mockup E41). */
  onSetNote?: (index: number, fields: NoteFields) => void;
  /** Sets a field of the workflow or pipeline: name, description, settings.*. */
  onSetWorkflow: (field: string, value: FieldValue) => void;
  /** Sets a mapping of the configuration of an action, e.g. with.params; an empty one removes it. */
  onSetMap?: (id: string, field: string, map: { key: string; value: string }[]) => void;
  /** Sets a list of the configuration (E14): of mappings, or of texts; null removes it. */
  onSetList?: (id: string, field: string, list: KeyValue[][] | null) => void;
  onSetTexts?: (id: string, field: string, texts: string[] | null) => void;
  /** Changes the list of parameters or outputs (E7c). */
  onEntry?: (edit: EntryEdit) => void;
  /** Changes a link; when is success, failure, always or an expression "{{ … }}"; type (pipelines) data or error. */
  onLinkChange: (index: number, change: LinkChange) => void;
  onDeleteLink: (index: number) => void;
  /** Sets the output of an executor on a link, in one step (mockup S56b, state exlink). */
  onLinkOutput?: (index: number, output: ExecutorOutput) => void;
  onRename: (from: string, to: string) => void;
  onHide: () => void;
  /** Pipelines: the fields around each transform (/validate), missing while the file has errors in its fields or links. */
  schemas?: Record<string, TransformSchemas>;
  /** The current or last run, to show the result of the selected action (mockup E8). */
  run?: RunView | null;
  /** A composite action showing a call from a run (mockup E44a, state inner): the step of that call. */
  innerOf?: string;
  /** Workflows: the results of the links in that run (mockup E23d), and how to show the card of one. */
  links?: LinkResults | null;
  onShowLink?: (index: number) => void;
  onShowInLog?: (actionId: string) => void;
  /** Workflows: shows the data of the action in the tab "Data" (mockup E23). */
  onShowData?: (actionId: string) => void;
  /** Input transforms that can propose their fields: opens "Detect fields" (S46). */
  onDetectFields?: (id: string) => void;
  /** Pipelines: runs the data preview up to a transform (S44). */
  onPreview?: (id: string) => void;
  /** Opens the help of the selected step (mockup E15c). */
  onHelp?: (id: string) => void;
  /** Choices of settings.onError (S72b): the workflows of the project, that of project.yaml and the open file. */
  onErrorChoices?: OnErrorChoices;
}

/**
 * The choices of settings.onError (ADR 0027): the workflows of the project with name and
 * folder (they are named by name, ADR 0032), the error workflow of project.yaml (a name) and
 * the file of the open workflow.
 */
export interface OnErrorChoices {
  workflows: Block[];
  project?: string;
  self?: string;
}

/** A change of a link in the panel. */
export interface LinkChange {
  when?: SettableKind | string;
  loop?: boolean;
  disabled?: boolean;
  type?: "data" | "error" | "info";
}

/** Pause after typing before a change is applied (decision for mockup E7). */
export const applyDelay = 500;

/** The fields of one file, each applying its input if it still waits for the pause. */
export interface Waiting {
  /** Adds a field to the inputs that saving the file applies first (#556); the result removes it again. */
  add: (apply: () => void) => () => void;
  /** Applies all inputs still waiting, e.g. before Ctrl+S saves the file. */
  apply: () => void;
}

export function createWaiting(): Waiting {
  const fields = new Set<() => void>();
  return {
    add: (apply) => {
      fields.add(apply);
      return () => {
        fields.delete(apply);
      };
    },
    apply: () => {
      for (const apply of [...fields]) apply();
    },
  };
}

/** The waiting fields of the file a field belongs to (FileView); outside of one, nothing applies them early. */
export const WaitingInputs = createContext<Waiting>(createWaiting());

/**
 * The panel shows a file that may not be changed (S129c: a composite action of a plugin):
 * fields, checkboxes and the editors of expressions and scripts are disabled, entries
 * cannot be added, moved or deleted.
 */
export const ReadOnly = createContext(false);

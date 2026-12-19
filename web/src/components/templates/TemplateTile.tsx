import type { TemplateKind } from "../../templates";
import { PipelineIcon, TemplateIcon, WorkflowIcon } from "../Icons";

export const kindLabel = (kind: TemplateKind) => (kind === "workflow" ? "Workflow" : kind === "pipeline" ? "Pipeline" : "Solution");

/** The tile of a template: its kind, in the colours of the categories (design/README.md 3.3). */
export function TemplateTile(props: { kind: TemplateKind }) {
  const Icon = props.kind === "workflow" ? WorkflowIcon : props.kind === "pipeline" ? PipelineIcon : TemplateIcon;
  return (
    <span
      aria-hidden="true"
      className="row-span-2 grid size-7 flex-none place-items-center rounded-md"
      style={{ background: props.kind === "pipeline" ? "var(--rn-kategorie-transformation)" : "var(--rn-kategorie-allgemein)", color: "var(--rn-tiefe-0)" }}
    >
      <Icon width={15} height={15} />
    </span>
  );
}

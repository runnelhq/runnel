import { useEffect, useState } from "react";
import { CodeIcon, CopyIcon, EyeIcon, FlaskIcon, FormIcon, LinesIcon, PipelineIcon, WorkflowIcon } from "../Icons";
import { IconButton } from "../ui/Button";
import { Views } from "../ui/Views";
import type { View } from "./types";
import { tip } from "../ui/Tooltip";

export function ViewSwitch(props: { view: View; onView: (v: View) => void; pipeline?: boolean; notAGraph?: boolean; document?: boolean; form?: boolean; overview?: boolean; test?: boolean }) {
  const views: [View, string, typeof CodeIcon][] = props.test
    ? [
        ["canvas", "Result", FlaskIcon],
        ["yaml", "YAML", CodeIcon],
      ]
    : props.document
    ? [
        ["canvas", "Preview", EyeIcon],
        ["yaml", "Text", LinesIcon],
      ]
    : props.form
      ? [
          ["canvas", props.overview ? "Overview" : "Form", FormIcon],
          ["yaml", "YAML", CodeIcon],
        ]
      : [
        ["canvas", "Canvas", props.pipeline ? PipelineIcon : WorkflowIcon],
        ["yaml", "YAML", CodeIcon],
      ];
  return (
    <Views
      label="View"
      value={props.view}
      options={views.map(([value, label, Icon]) => ({
        value,
        icon: <Icon width={14} height={14} />,
        label:
          value === "canvas" && props.notAGraph ? (
            <>
              {label}
              <span data-testid="not-a-graph" className="size-1.5 rounded-full bg-destructive" />
            </>
          ) : (
            label
          ),
        tooltip: value === "canvas" && props.notAGraph ? "The file has errors: the canvas shows where they are" : undefined,
      }))}
      onChange={props.onView}
    />
  );
}

export function Badge(props: {
  children: React.ReactNode;
  tooltip?: string;
  testId?: string;
  tone?: "error" | "warning" | "accent";
  onClick?: () => void;
}) {
  const tone =
    props.tone === "error"
      ? "bg-danger-soft text-status-failed"
      : props.tone === "warning"
        ? "bg-warning-soft text-warning"
        : props.tone === "accent"
          ? "bg-accent text-accent-foreground"
          : "bg-secondary text-secondary-foreground";
  return (
    <span
      {...tip(props.tooltip)}
      data-testid={props.testId}
      role={props.onClick ? "button" : undefined}
      tabIndex={props.onClick ? 0 : undefined}
      onClick={props.onClick}
      onKeyDown={(e) => props.onClick && (e.key === "Enter" || e.key === " ") && props.onClick()}
      className={`inline-flex h-5 items-center gap-1 rounded-full px-2 text-2xs font-semibold whitespace-pre-line ${tone}${props.onClick ? " cursor-pointer" : ""}`}
    >
      {props.children}
    </span>
  );
}

/** "Copy path" as a symbol next to the file name (mockups E7/E8, E48): the full path of the file; null until the folder of the project is known. In the header that of the project (mockup E58). */
export function CopyPath({ path, project }: { path: string | null; project?: boolean }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = setTimeout(() => setCopied(false), 1500);
    return () => clearTimeout(t);
  }, [copied]);
  return (
    <IconButton
      size={30}
      framed
      label={copied ? "Copied" : project ? "Copy project path" : "Copy path"}
      tooltip={project ? "Copy the project path" : "Copy the file path"}
      disabled={path === null}
      onClick={() => navigator.clipboard.writeText(path ?? "").then(() => setCopied(true), () => setCopied(false))}
    >
      {copied ? "✔" : <CopyIcon width={14} height={14} />}
    </IconButton>
  );
}

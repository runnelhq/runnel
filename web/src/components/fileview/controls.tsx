import { useEffect, useState } from "react";
import { CodeIcon, CopyIcon, EyeIcon, FlaskIcon, FormIcon, LinesIcon, PipelineIcon, WorkflowIcon } from "../Icons";
import type { View } from "./types";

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
    <div role="group" aria-label="View" className="inline-flex gap-0.5 rounded-md border border-border bg-muted p-0.5">
      {views.map(([v, label, Icon]) => (
        <button
          key={v}
          type="button"
          aria-pressed={props.view === v}
          title={v === "canvas" && props.notAGraph ? "The file has errors: the canvas shows where they are" : undefined}
          onClick={() => props.onView(v)}
          className="inline-flex cursor-pointer items-center gap-1.5 rounded-sm px-2 py-0.75 text-xs text-muted-foreground aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-sm"
        >
          <Icon width={14} height={14} />
          {label}
          {v === "canvas" && props.notAGraph && <span data-testid="not-a-graph" className="size-1.5 rounded-full bg-destructive" />}
        </button>
      ))}
    </div>
  );
}

export function Badge(props: {
  children: React.ReactNode;
  title?: string;
  testId?: string;
  tone?: "error" | "warning" | "accent";
  onClick?: () => void;
}) {
  const tone =
    props.tone === "error"
      ? "bg-danger-soft text-destructive"
      : props.tone === "warning"
        ? "bg-warning-soft text-warning"
        : props.tone === "accent"
          ? "bg-accent text-accent-foreground"
          : "bg-secondary text-secondary-foreground";
  return (
    <span
      title={props.title}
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

export function IconButton(props: {
  children: React.ReactNode;
  title: string;
  /** Accessible name if it differs from the title, e.g. for a toggle whose title changes. */
  label?: string;
  /** Makes the button a toggle (aria-pressed). */
  pressed?: boolean;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      title={props.title}
      aria-label={props.label ?? props.title.replace(/ \(.*\)$/, "")}
      aria-pressed={props.pressed}
      disabled={props.disabled}
      onClick={props.onClick}
      className="grid size-7 cursor-pointer place-items-center rounded-md border border-input bg-background text-foreground hover:bg-muted aria-pressed:border-ring aria-pressed:bg-accent aria-pressed:text-accent-foreground disabled:cursor-default disabled:text-muted-foreground disabled:opacity-50 disabled:hover:bg-background"
    >
      {props.children}
    </button>
  );
}

export function SmallButton(props: { children: React.ReactNode; onClick: () => void; title?: string; ariaLabel?: string }) {
  return (
    <button
      type="button"
      title={props.title}
      aria-label={props.ariaLabel}
      onClick={props.onClick}
      className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2.5 text-xs font-medium hover:bg-muted"
    >
      {props.children}
    </button>
  );
}

/** "Copy path" as a symbol next to the file name (mockups E7/E8, E48): the full path of the file. */
export function CopyPath(props: { path: string }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = setTimeout(() => setCopied(false), 1500);
    return () => clearTimeout(t);
  }, [copied]);
  return (
    <SmallButton
      title="Copy the file path"
      ariaLabel={copied ? "Copied" : "Copy path"}
      onClick={() => navigator.clipboard.writeText(props.path).then(() => setCopied(true), () => setCopied(false))}
    >
      {copied ? "✔" : <CopyIcon width={14} height={14} />}
    </SmallButton>
  );
}

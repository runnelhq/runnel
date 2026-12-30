import { linkColors } from "./components/LinkKinds";
import { tip } from "./components/ui/Tooltip";

// The join modes of an action with several incoming links (ADR 0003, addendum K3; mockup
// design/mockups/e26-join.html): symbol, name and a sentence each, for the chip at the node,
// the choice in the properties panel, the form of project.yaml and the tab "Data".

export type JoinMode = "all" | "allSucceeded" | "first" | "each";

/** In the order of the choices (panel and project.yaml). */
export const joinModes: JoinMode[] = ["all", "allSucceeded", "first", "each"];

export const isJoinMode = (v: unknown): v is JoinMode => joinModes.includes(v as JoinMode);

export const joinName: Record<JoinMode, string> = { all: "all", allSucceeded: "all succeeded", first: "first", each: "each" };

export const joinTip: Record<JoinMode, string> = {
  all: "starts once every incoming link is decided and at least one was followed",
  allSucceeded: "starts when every incoming link was followed; skipped as soon as one is not",
  first: "starts on the first incoming link that is followed",
  each: "runs once for each incoming link that is followed",
};

/** "Join: all succeeded – starts when …", the tooltip of the chip and of the choices. */
export const joinTitle = (mode: JoinMode) => `Join: ${joinName[mode]} – ${joinTip[mode]}`;

/** The join that applies to an action: its own, else the default of the project (settings.defaultJoin), else all. */
export const effectiveJoin = (join: string | undefined, projectDefault: string | undefined): string => join || projectDefault || "all";

/**
 * The symbol of a join mode: ∧ all, ∨ first, ⇉ each and, for allSucceeded, the ∧ of all with a
 * raised ✔ in the colour of the success link (decided for mockup E26). Unknown modes have none.
 */
export function JoinSymbol(props: { mode: string; className?: string }) {
  if (!isJoinMode(props.mode)) return null;
  const sign = { all: "∧", allSucceeded: "∧", first: "∨", each: "⇉" }[props.mode];
  return (
    <span aria-hidden="true" className={"inline-flex items-baseline font-sans font-bold text-foreground " + (props.className ?? "")}>
      {sign}
      {props.mode === "allSucceeded" && (
        // oxlint-disable-next-line runnel/fixed-text-size -- raised sign beside the symbol, not a text (mockup E26)
        <span className="ml-px -translate-y-0.75 text-[8px]" style={{ color: linkColors.success }}>
          ✔
        </span>
      )}
    </span>
  );
}

/** The chip of a join above a node (mockup E26), also in sentences of the tab "Data": "∧✔ join: allSucceeded". */
export function JoinChip(props: { mode: string }) {
  return (
    <span
      {...tip(isJoinMode(props.mode) ? joinTitle(props.mode) : `join: ${props.mode}`)}
      data-testid="join"
      className="inline-flex h-4.5 items-center rounded-sm border border-border bg-card px-1.5 font-mono text-2xs font-medium whitespace-nowrap text-muted-foreground"
    >
      <JoinSymbol mode={props.mode} className="mr-1 text-2xs" />
      join: {props.mode}
    </span>
  );
}

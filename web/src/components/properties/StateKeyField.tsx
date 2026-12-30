import { useContext, useMemo, type ComponentProps } from "react";
import type { ExprContext } from "../../expressions";
import { openState, RunEnvironment, settersOf, useStateList, usageOf, type StateKey, type StateList } from "../../state";
import { ExpressionInput } from "../lazy";
import { TextButton } from "../ui/Button";
import { ExpressionField } from "./ExpressionField";

/** The context with the keys of the project as suggestions (format runnel-state-key, mockup S165). */
function useKeyContext(ctx: ExprContext, list: StateList | null): ExprContext {
  return useMemo(() => ({ ...ctx, keys: (list?.keys ?? []).map((k) => ({ name: k.key, ...usageOf(k) })) }), [ctx, list]);
}

/** The key of a value in the state, with its value and what is odd about it. */
export function StateKeyField(props: Omit<ComponentProps<typeof ExpressionField>, "below">) {
  const list = useStateList();
  return <ExpressionField {...props} ctx={useKeyContext(props.ctx, list)} below={<AboutKey list={list} name={props.value} onReplace={props.onCommit} />} />;
}

/** The same in an entry of the list "values"; in a table only the hint has room. */
export function StateKeyInput(props: Omit<ComponentProps<typeof ExpressionInput>, "onExpand"> & { compact?: boolean }) {
  const { compact, ...rest } = props;
  const list = useStateList();
  return (
    <>
      <ExpressionInput {...rest} ctx={useKeyContext(props.ctx, list)} />
      <AboutKey list={list} name={props.value} compact={compact} onReplace={props.onCommit} />
    </>
  );
}

function AboutKey(props: { list: StateList | null; name: string; compact?: boolean; onReplace: (key: string) => void }) {
  const environment = useContext(RunEnvironment);
  const { list, name, compact } = props;
  const k = list?.keys.find((k) => k.key === name);
  if (!list || !k) return null;
  const values = list.values.filter((v) => v.key === name);
  const value = values.find((v) => v.environment === environment);
  if (compact) return k.hint ? <div className="mt-0.5 text-2xs text-warning">{usageOf(k).warning}</div> : null;
  return (
    <div data-testid="state-key" className="text-2xs">
      <div className="mt-1 flex gap-1 text-muted-foreground">
        <span className="min-w-0 truncate">
          {environment && `${environment}: `}
          {value ? <span className="font-mono">{value.text}</span> : "not stored yet"}
        </span>
        <span>·</span>
        <TextButton className="shrink-0 text-2xs" onClick={() => openState({ environment: value ? environment : null, key: name })}>
          Show in State
        </TextButton>
      </div>
      <KeyWarning k={k} onReplace={props.onReplace} />
    </div>
  );
}

function KeyWarning({ k, onReplace }: { k: StateKey; onReplace: (key: string) => void }) {
  if (!k.hint) return null;
  const { title, names } = settersOf(k);
  return (
    <div role="note" className="mt-2 rounded-md bg-warning-soft px-2.5 py-2 text-foreground">
      <b className="mb-0.5 block text-warning">⚠ {k.hint === "set-twice" ? title : "Read, but never set"}</b>
      {k.hint === "set-twice" ? (
        <>
          <span className="font-mono">{names.slice(0, -1).join(", ")}</span> and <span className="font-mono">{names.at(-1)}</span> replace each other&apos;s value.
        </>
      ) : (
        <>
          The step always gets its default.{" "}
          {k.suggestion && (
            <TextButton className="text-2xs" onClick={() => onReplace(k.suggestion!)}>
              Replace with {k.suggestion}
            </TextButton>
          )}
        </>
      )}
    </div>
  );
}

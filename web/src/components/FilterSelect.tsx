import { CloseButton } from "./CloseButton";
import { ChevronIcon } from "./Icons";

/** A select of the filter bar; a set filter is highlighted and has × to clear it. */
export function FilterSelect(props: { label: string; value: string; all?: string; options: string[][]; onChange: (v: string) => void }) {
  const set = props.value !== "";
  return (
    <span
      className={
        "relative inline-flex h-7 shrink-0 items-center gap-1.5 rounded-md border pr-2 pl-2.5 text-xs whitespace-nowrap " +
        (set ? "border-ring bg-accent text-accent-foreground" : "border-input bg-background")
      }
    >
      <span className={set ? "opacity-80" : "text-muted-foreground"}>{props.label}</span>
      <select
        aria-label={props.label}
        value={props.value}
        onChange={(e) => props.onChange(e.target.value)}
        className="max-w-55 cursor-pointer appearance-none border-0 bg-transparent p-0 pr-4 text-xs text-inherit outline-none"
      >
        <option value="">{props.all ?? "All"}</option>
        {props.options.map(([v, label]) => (
          <option key={v} value={v}>
            {label}
          </option>
        ))}
      </select>
      {set ? (
        <CloseButton size="chip" label={`Clear ${props.label.toLowerCase()}`} tooltip="Clear" onClick={() => props.onChange("")} className="-ml-4" />
      ) : (
        <ChevronIcon open width={14} height={14} className="pointer-events-none -ml-4 text-muted-foreground" />
      )}
    </span>
  );
}

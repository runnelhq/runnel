import { CloseButton } from "./CloseButton";
import { Select } from "./ui/Select";

/** A choice of the filter bar with its name inside; a set filter is highlighted and has × to clear it. */
export function FilterSelect(props: { label: string; value: string; all?: string; options: string[][]; onChange: (v: string) => void }) {
  const set = props.value !== "";
  return (
    <span className="relative inline-flex max-w-75 min-w-0">
      <Select
        label={props.label}
        prefix={props.label}
        marked={set}
        value={props.value}
        options={[{ value: "", label: props.all ?? "All" }, ...props.options.map(([value, label]) => ({ value, label }))]}
        onChange={props.onChange}
      />
      {set && <CloseButton size="chip" label={`Clear ${props.label.toLowerCase()}`} tooltip="Clear" onClick={() => props.onChange("")} className="absolute top-1.75 right-1.75" />}
    </span>
  );
}

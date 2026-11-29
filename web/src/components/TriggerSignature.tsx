import { useEffect, useRef, type ReactNode } from "react";
import type { FieldChange } from "../forms";
import type { Problem } from "../workflow";
import { ExternalIcon } from "./Icons";
import { Field, TextInput, inputClass } from "./properties/controls";
import { SecretInput } from "./SecretField";

/**
 * The signature of an HTTP trigger (auth: { hmac: … }, S38d) in the form (mockup E24,
 * design/mockups/e24-hmac.html): secret, header, prefix, algorithm and encoding always
 * visible; the list of values (key) and the signed time (payload, timestamp) as boxes to
 * tick; the header the caller sends, built from the fields. Messages of validate stand at
 * the field of their path. Each change writes one field through POST /forms/edit.
 */

/** Examples for GitHub, Shopify, Stripe and Slack in the cookbook of the website (decision for E24). */
export const signatureExamples = "https://runnelhq.github.io/handbuch/kochbuch-webhook-github.html?lang=en";

const at = "$.with.auth.hmac";
const str = (v: unknown) => (typeof v === "string" ? v : v === undefined || v === null ? "" : String(v));
const isMap = (v: unknown): v is Record<string, unknown> => !!v && typeof v === "object" && !Array.isArray(v);

/** The help of the choice "Caller signs in with" for a signature, with the link to the examples. */
export function SignatureHelp() {
  return (
    <div className="mt-1 text-2xs text-muted-foreground">
      The caller signs the body with a secret you share with it and sends the signature in a header ·{" "}
      <a
        href={signatureExamples}
        target="_blank"
        rel="noopener noreferrer"
        title={`Opens the documentation in the browser: examples for GitHub, Shopify, Stripe and Slack\n${signatureExamples}`}
        className="whitespace-nowrap text-primary underline underline-offset-2"
      >
        Examples for GitHub, Shopify, Stripe and Slack
        <ExternalIcon width={11} height={11} className="ml-0.5 inline align-[-1px]" />
      </a>
    </div>
  );
}

/** The paths of the messages that the fields of a signature show; the others stand under the choice. */
export function signaturePaths(hmac: unknown, list: boolean): string[] {
  const h = isMap(hmac) ? hmac : {};
  const paths = ["secret", "header", "prefix", "algorithm", "encoding", "timestamp"];
  if (list || h.key !== undefined) paths.push("key");
  if (h.timestamp !== undefined || h.payload !== undefined) paths.push("payload");
  if (h.timestamp !== undefined) paths.push("timestamp.header", "timestamp.key", "timestamp.maxAge");
  return paths.map((p) => `${at}.${p}`);
}

export function SignatureFields(props: {
  hmac: unknown;
  problems: Problem[];
  /** The box "The header holds a list of values" ticked before a key is written. */
  list: boolean;
  onList: (on: boolean) => void;
  /** The field to focus once it is there, e.g. after choosing the signature. */
  focus: string | null;
  onFocused: () => void;
  onChange: (c: FieldChange) => void;
}) {
  const h = isMap(props.hmac) ? props.hmac : {};
  const ts = isMap(h.timestamp) ? h.timestamp : h.timestamp !== undefined ? {} : null;
  const list = props.list || h.key !== undefined;
  const root = useRef<HTMLDivElement>(null);
  const on = (p: string) => props.problems.filter((x) => x.path === `${at}.${p}`);
  const set = (name: string, value: string | null) => props.onChange({ field: `with.auth.hmac.${name}`, value });
  const { focus, onFocused } = props;

  useEffect(() => {
    const el = focus && root.current?.querySelector<HTMLInputElement>(`[data-field="${focus}"] input:not([disabled])`);
    if (el) {
      el.focus();
      onFocused();
    }
  }, [focus, onFocused, props.hmac, list]);

  const toggleTime = (tick: boolean) => {
    if (tick) {
      if (!str(h.payload).includes("{timestamp}")) set("payload", "{timestamp}.{body}");
      props.onChange({ field: "with.auth.hmac.timestamp", map: [{ key: "header", value: "" }] });
    } else {
      props.onChange({ field: "with.auth.hmac.timestamp", value: null });
      set("payload", null);
    }
  };
  const payload =
    ts || h.payload !== undefined ? (
      <Field label="Signed text" fieldKey="with.auth.hmac.payload" keyLabel="payload" required={!!ts} problems={on("payload")}>
        {(f) => <PayloadInput id={f.id} invalid={f.invalid} value={h.payload === undefined ? "" : str(h.payload)} onCommit={(v) => set("payload", v === "" ? null : v)} />}
      </Field>
    ) : null;

  return (
    <div ref={root}>
      <Field label="Secret" fieldKey="with.auth.hmac.secret" required problems={on("secret")} help="The secret of the webhook; the caller and Runnel both know it">
        {(f) => <SecretInput id={f.id} invalid={f.invalid} value={str(h.secret)} onChange={(v) => set("secret", v)} />}
      </Field>
      <Field label="Header" fieldKey="with.auth.hmac.header" required problems={on("header")}>
        {(f) => <TextInput id={f.id} invalid={f.invalid} mono value={str(h.header)} onCommit={(v) => set("header", v)} />}
      </Field>
      <div className="grid grid-cols-3">
        <Field label="Prefix" fieldKey="with.auth.hmac.prefix" keyLabel="prefix" labelEnd={<span className="font-normal text-muted-foreground">optional</span>} problems={on("prefix")} help="Text before the signature">
          {(f) => <TextInput id={f.id} invalid={f.invalid} mono placeholder="none" value={str(h.prefix)} onCommit={(v) => set("prefix", v === "" ? null : v)} />}
        </Field>
        <Field label="Algorithm" fieldKey="with.auth.hmac.algorithm" keyLabel="algorithm" problems={on("algorithm")} help="sha256 or sha512">
          {(f) => <DefaultSelect id={f.id} invalid={f.invalid} value={str(h.algorithm)} options={["sha256", "sha512"]} onChange={(v) => set("algorithm", v)} />}
        </Field>
        <Field label="Encoding" fieldKey="with.auth.hmac.encoding" keyLabel="encoding" problems={on("encoding")} help="hex or base64">
          {(f) => <DefaultSelect id={f.id} invalid={f.invalid} value={str(h.encoding)} options={["hex", "base64"]} onChange={(v) => set("encoding", v)} />}
        </Field>
      </div>

      <Option
        label="The header holds a list of values"
        help={
          <>
            Like <span className="font-mono">t=1732884000,v1=5257a8…</span>; the signatures are the values with one key
          </>
        }
        fieldKey="with.auth.hmac.key"
        checked={list}
        onChange={(tick) => {
          props.onList(tick);
          if (!tick && h.key !== undefined) set("key", null);
        }}
      >
        <div className="grid grid-cols-[192px_1fr]">
          <Field label="Key of the signature" fieldKey="with.auth.hmac.key" keyLabel="key" required problems={on("key")} help="One matching value is enough">
            {(f) => <TextInput id={f.id} invalid={f.invalid} mono value={str(h.key)} onCommit={(v) => set("key", v)} />}
          </Field>
        </div>
      </Option>

      <Option
        label="The time is signed too"
        help="The caller signs a time with the body; older calls are refused"
        fieldKey="with.auth.hmac.timestamp"
        checked={!!ts}
        problems={on("timestamp")}
        onChange={toggleTime}
      >
        {payload}
        {ts && (
          <>
            <TimeSource ts={ts} list={list} problems={[...on("timestamp.header"), ...on("timestamp.key")]} onChange={props.onChange} />
            <div className="grid grid-cols-[272px_1fr]">
              <Field label="Max age" fieldKey="with.auth.hmac.timestamp.maxAge" keyLabel="timestamp.maxAge" problems={on("timestamp.maxAge")} help="At most 1h; earlier or later">
                {(f) => (
                  <Defaulted shown={ts.maxAge === undefined} right="right-2">
                    <TextInput id={f.id} invalid={f.invalid} mono placeholder="5m" value={str(ts.maxAge)} onCommit={(v) => set("timestamp.maxAge", v === "" ? null : v)} />
                  </Defaulted>
                )}
              </Field>
            </div>
          </>
        )}
      </Option>
      {!ts && payload}
      <CallerSends hmac={h} list={list} errors={props.problems.some((p) => p.severity === "error")} />
    </div>
  );
}

/** A box to tick with its explanation; ticked, its fields follow indented. */
function Option(props: {
  label: string;
  help: ReactNode;
  fieldKey: string;
  checked: boolean;
  problems?: Problem[];
  onChange: (checked: boolean) => void;
  children: ReactNode;
}) {
  return (
    <>
      <label className="mx-4 mb-2 flex cursor-pointer items-start gap-2 text-xs" data-option={props.fieldKey}>
        <input type="checkbox" checked={props.checked} onChange={(e) => props.onChange(e.target.checked)} className="mt-0.5 size-3.5 shrink-0 accent-primary" />
        <span className="min-w-0">
          <b className="font-medium">{props.label}</b>
          <span className="mt-px block text-2xs text-muted-foreground">{props.help}</span>
        </span>
        <span className="ml-auto pt-0.5 font-mono text-[10px] whitespace-nowrap text-muted-foreground">{props.fieldKey}</span>
      </label>
      {props.problems && props.problems.length > 0 && (
        <div role="alert" className="-mt-1 mr-4 mb-2 ml-[38px] text-2xs text-destructive">
          {props.problems.map((p, i) => (
            <div key={i}>✖ {p.message}</div>
          ))}
        </div>
      )}
      {props.checked && <div className="mb-2.5 ml-[22px] border-l-2 border-border pt-2">{props.children}</div>}
    </>
  );
}

/** "The time comes" in its own header or with a key in the signature header (only with a list). */
function TimeSource(props: { ts: Record<string, unknown>; list: boolean; problems: Problem[]; onChange: (c: FieldChange) => void }) {
  const { ts } = props;
  const byKey = ts.key !== undefined;
  // The new field first: removing the last field of timestamp would remove timestamp.
  const choose = (to: "header" | "key") => {
    if (to === "key" ? byKey : !byKey) return;
    props.onChange({ field: `with.auth.hmac.timestamp.${to}`, value: "" });
    props.onChange({ field: `with.auth.hmac.timestamp.${to === "key" ? "header" : "key"}`, value: null });
  };
  const radio = (to: "header" | "key", label: string, input: ReactNode, disabled = false) => (
    <div className={"grid grid-cols-[16px_190px_1fr] items-center gap-1.5 text-xs " + (disabled || (to === "key") !== byKey ? "text-muted-foreground" : "")}>
      <input type="radio" name="timestamp-source" aria-label={label} checked={(to === "key") === byKey} disabled={disabled} onChange={() => choose(to)} className="size-3.5 accent-primary" />
      <span>{label}</span>
      {input}
    </div>
  );
  return (
    <Field label="The time comes" fieldKey="with.auth.hmac.timestamp.header" keyLabel="timestamp.header | timestamp.key" problems={props.problems} help="Unix seconds">
      {(f) => (
        <div className="grid gap-1.5" role="radiogroup" aria-label="The time comes">
          {radio(
            "header",
            "In its own header",
            <TextInput
              id={f.id}
              invalid={f.invalid && !byKey}
              mono
              placeholder="e.g. X-Request-Timestamp"
              value={str(ts.header)}
              onCommit={(v) => {
                props.onChange({ field: "with.auth.hmac.timestamp.header", value: v });
                if (byKey) props.onChange({ field: "with.auth.hmac.timestamp.key", value: null });
              }}
            />,
          )}
          {radio(
            "key",
            "In the signature header, key",
            props.list ? (
              <TextInput
                id={`${f.id}-key`}
                invalid={f.invalid && byKey}
                mono
                value={str(ts.key)}
                onCommit={(v) => {
                  props.onChange({ field: "with.auth.hmac.timestamp.key", value: v });
                  if (!byKey) props.onChange({ field: "with.auth.hmac.timestamp.header", value: null });
                }}
              />
            ) : (
              <input disabled aria-label="Key of the time" placeholder="needs a list of values" className={inputClass(false, true) + " border-dashed bg-muted"} />
            ),
            !props.list,
          )}
        </div>
      )}
    </Field>
  );
}

/** A choice with its default value marked "default" while the file has none. */
function DefaultSelect(props: { id: string; invalid: boolean; value: string; options: string[]; onChange: (value: string | null) => void }) {
  const options = props.value && !props.options.includes(props.value) ? [...props.options, props.value] : props.options;
  return (
    <Defaulted shown={props.value === ""} right="right-7">
      <select
        id={props.id}
        value={props.value || props.options[0]}
        // The default again removes the field: "default" shows as long as nothing is written.
        onChange={(e) => props.onChange(e.target.value === props.options[0] ? null : e.target.value)}
        className={inputClass(props.invalid, true) + " cursor-pointer"}
      >
        {options.map((o) => (
          <option key={o} value={o}>
            {o}
          </option>
        ))}
      </select>
    </Defaulted>
  );
}

function Defaulted(props: { shown: boolean; right: string; children: ReactNode }) {
  return (
    <div className="relative">
      {props.children}
      {props.shown && <span className={"pointer-events-none absolute top-1/2 -translate-y-1/2 text-[10px] text-muted-foreground " + props.right}>default</span>}
    </div>
  );
}

const placeholderPattern = /(\{body\}|\{timestamp\})/;

/** The signed text: {body} and {timestamp} in the color of expressions while the field is not being edited. */
function PayloadInput(props: { id: string; invalid: boolean; value: string; onCommit: (value: string) => void }) {
  return (
    <div className="relative [&:focus-within>div]:hidden [&:not(:focus-within)_input]:text-transparent">
      <TextInput id={props.id} invalid={props.invalid} mono value={props.value} onCommit={props.onCommit} />
      <div aria-hidden="true" className="pointer-events-none absolute inset-0 flex items-center overflow-hidden border border-transparent px-2 font-mono text-xs whitespace-pre">
        {props.value.split(placeholderPattern).map((part, i) =>
          placeholderPattern.test(part) ? (
            <span key={i} className="rounded-[3px] bg-expression-soft text-expression">
              {part}
            </span>
          ) : (
            <span key={i}>{part}</span>
          ),
        )}
      </div>
    </div>
  );
}

/** maxAge as words for "The caller sends", e.g. 5m → 5 minutes. */
function age(text: string): string {
  const m = /^(\d+)([smh])$/.exec(text);
  if (!m) return text;
  const unit = { s: "second", m: "minute", h: "hour" }[m[2] as "s" | "m" | "h"];
  return `${m[1]} ${unit}${m[1] === "1" ? "" : "s"}`;
}

/** The header the caller sends, built from the fields (like the address of the trigger, E20). */
function CallerSends(props: { hmac: Record<string, unknown>; list: boolean; errors: boolean }) {
  const h = props.hmac;
  const header = str(h.header);
  if (!header) return null;
  const ts = isMap(h.timestamp) ? h.timestamp : null;
  const tsKey = ts ? str(ts.key) : "";
  const key = str(h.key);
  const payload = h.payload === undefined ? "{body}" : str(h.payload);
  const signed = payload === "{body}" ? "the body" : `“${payload.replaceAll("{body}", "body").replaceAll("{timestamp}", tsKey || "timestamp")}”`;
  const hmac = <span className="text-muted-foreground">{`<HMAC-${(str(h.algorithm) || "sha256").toUpperCase()} of ${signed}, ${str(h.encoding) || "hex"}>`}</span>;
  const seconds = <span className="text-muted-foreground">{"<Unix seconds>"}</span>;
  const maxAge = ts ? age(str(ts.maxAge) || "5m") : "";
  const line = (name: string, value: ReactNode) => (
    <span className="mt-[3px] block truncate font-mono text-xs">
      <span className="font-semibold text-foreground">{name}:</span> {value}
    </span>
  );
  return (
    <div className="mx-4 mt-0.5 mb-3 rounded-sm bg-muted px-2.5 py-1.5 text-2xs" data-testid="caller-sends">
      <b className="font-semibold">The caller sends</b>
      {props.errors ? (
        <span className="mt-0.5 block text-muted-foreground">Shown when the fields marked ✖ are correct.</span>
      ) : (
        <>
          {line(
            header,
            <>
              {tsKey && (
                <>
                  {tsKey}={seconds},
                </>
              )}
              {props.list && key ? `${key}=` : ""}
              {str(h.prefix)}
              {hmac}
            </>,
          )}
          {ts && !tsKey && str(ts.header) && line(str(ts.header), seconds)}
          <span className="mt-[3px] block text-muted-foreground">
            {key || ts
              ? `Refused with 401 when ${key ? `no value of ${key} matches` : "the signature does not match"}${ts ? ` or the time is more than ${maxAge} off the clock of the server` : ""}.`
              : "Without the header or with another signature the call is refused with 401."}
          </span>
        </>
      )}
    </div>
  );
}

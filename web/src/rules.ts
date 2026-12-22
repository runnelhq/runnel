import rules from "./rules.json";

/**
 * Rules of the server the editor applies itself, e.g. while a name is typed. They are data in
 * rules.json, which a test of the server compares with its own rules
 * (internal/server/editing/rules_test.go): a rule changes in both places or the test fails.
 */

/** Names as the server accepts them: ids of steps, building blocks (ADR 0032), variables, secrets, keys of a configuration. */
export const validNames = {
  step: new RegExp(rules.names.step),
  block: new RegExp(rules.names.block),
  variable: new RegExp(rules.names.variable),
  secret: new RegExp(rules.names.secret),
  configKey: new RegExp(rules.names.configKey),
};

/** Names a composite action may use besides with (S95): no params, vars, env or request. */
export const compositeRoots: ReadonlySet<string> = new Set(rules.compositeRoots);

/**
 * Whether the field name of a transform of the given type is evaluated once per run, before the first
 * record (S79): the path of the outputs, the values of core.constant. Its expressions know no record (E33).
 */
export const isOncePerRun = (type: string, name: string): boolean => (rules.oncePerRun as Record<string, string[]>)[type]?.includes(name) ?? false;

/** The outputs of the executors that name a target, in the order of the mockup. */
export const executorOutputs = rules.executorOutputs as Record<string, ("results" | "rows" | "outputs")[]>;

/** The fields an error link adds to a record. */
export const errorFields: ReadonlySet<string> = new Set(rules.errorFields);

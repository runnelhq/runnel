package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/runnelhq/runnel/internal/atomicfile"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/textenc"
)

type stateOptions struct {
	environment string
	// chosen: --environment is given; list, export and import then take only that one.
	chosen     bool
	historyDir string
	json       bool
	typ        string
	output     string
}

func newStateCommand() *cobra.Command {
	var o stateOptions
	cmd := &cobra.Command{
		Use:   "state",
		Short: "Show and change the values a project keeps between runs",
		Long: "Shows and changes the state of a project (ADR 0036): the values its workflows keep from one run\n" +
			"to the next with core.set-state, e.g. up to which point in time rows were loaded. They lie outside\n" +
			"the project, next to its run history, separately for each environment.\n\n" +
			"get, set and delete use the default environment of the project unless --environment names another\n" +
			"one; list, export and import use all of them. A change counts from the next run on: a run that has\n" +
			"already read the key and sets it fails instead of replacing the change.\n\n" +
			"The service keeps its state in %ProgramData%\\runnel\\history; pass that folder with --history-dir\n" +
			"(as administrator).",
		Args: cobra.NoArgs,
	}
	list := &cobra.Command{
		Use:   "list [project-dir]",
		Short: "List the values of a project",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return listState(cmd.Context(), cmd.OutOrStdout(), dirArg(args), o)
		},
	}
	get := &cobra.Command{
		Use:   "get KEY [project-dir]",
		Short: "Print the value of a key",
		Long:  "Prints the value of a key, and nothing else; exit code 1 if it has none.",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return getState(cmd.Context(), cmd.OutOrStdout(), args[0], dirArg(args[1:]), o)
		},
	}
	set := &cobra.Command{
		Use:   "set KEY VALUE [project-dir]",
		Short: "Set the value of a key",
		Long: "Sets the value of a key. Without --type it keeps the type of the present value; a new one is a text,\n" +
			"which core.get-state converts to its own type. Put -- before a value that starts with a minus sign.\n" +
			"The state is not encrypted: for passwords and tokens, use \"runnel secret set\".",
		Example: "  runnel state set orders.changed 2026-12-01T00:00:00Z --type datetime\n" +
			"  runnel state set orders.last-id 4711 D:\\flows --environment prod\n" +
			"  runnel state set --type int stock.offset -- -5",
		Args: cobra.RangeArgs(2, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			return setState(cmd.Context(), cmd.OutOrStdout(), args[0], args[1], dirArg(args[2:]), o, time.Now())
		},
	}
	set.Flags().StringVar(&o.typ, "type", "", "type of the value: string, int, decimal, float, bool, date, datetime or json")
	del := &cobra.Command{
		Use:   "delete KEY [project-dir]",
		Short: "Delete the value of a key, as if no run had set it yet",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return deleteState(cmd.Context(), cmd.OutOrStdout(), args[0], dirArg(args[1:]), o)
		},
	}
	export := &cobra.Command{
		Use:   "export [project-dir]",
		Short: "Write the values as JSON, for \"runnel state import\"",
		Long:  "Writes the values as JSON, e.g. for a project that was moved or for another computer.",
		Example: "  runnel state export D:\\flows --output state.json\n" +
			"  runnel state import state.json E:\\flows",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return exportState(cmd.Context(), cmd.OutOrStdout(), dirArg(args), o)
		},
	}
	export.Flags().StringVar(&o.output, "output", "", "write to this file and replace it if it exists; empty: to stdout")
	imp := &cobra.Command{
		Use:   "import FILE [project-dir]",
		Short: "Store the values of a file of \"runnel state export\"",
		Long: "Stores the values of a file of \"runnel state export\" (- for stdin), all or none. They replace\n" +
			"those of the same keys; other keys stay as they are.",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return importState(cmd, args[0], dirArg(args[1:]), o)
		},
	}
	for _, c := range []*cobra.Command{list, get, set, del, export, imp} {
		c.Flags().StringVar(&o.environment, "environment", "", "environment of the project")
		historyDirFlag(c, &o.historyDir, defaultHistoryHint)
		c.PreRun = func(cmd *cobra.Command, _ []string) { o.chosen = cmd.Flags().Changed("environment") }
	}
	for _, c := range []*cobra.Command{list, get} {
		c.Flags().BoolVar(&o.json, "json", false, "print as JSON")
	}
	cmd.AddCommand(list, get, set, del, export, imp)
	return cmd
}

// stateProject is the project of a command and where its state is.
type stateProject struct {
	root, dir string
	project   *model.Project
	// environment is the one of get, set and delete.
	environment string
	// only is the environment given for list, export and import; nil: all.
	only *string
}

func openState(dir string, o stateOptions) (stateProject, error) {
	root, err := findProject(dir)
	if err != nil {
		return stateProject{}, err
	}
	p := stateProject{root: root, environment: o.environment}
	// With errors, e.g. in a connection, the project still names its environments.
	if p.project, err = model.LoadProject(root); p.project == nil {
		return stateProject{}, err
	}
	if o.chosen {
		p.only = &p.environment
	} else {
		p.environment = p.project.DefaultEnvironment
	}
	p.dir, err = runOptions{historyDir: o.historyDir}.dataDir(root)
	return p, err
}

// checkEnvironment refuses to store values no run would read.
func (p stateProject) checkEnvironment(name string) error {
	if name == "" || p.project.Environments[name] != nil {
		return nil
	}
	known := "the project has none"
	if names := slices.Sorted(maps.Keys(p.project.Environments)); len(names) > 0 {
		known = "available: " + strings.Join(names, ", ")
	}
	return fmt.Errorf("unknown environment %q (%s)", name, known)
}

// forEnvironment names an environment in messages.
func forEnvironment(name string) string {
	if name == "" {
		return "runs without environment"
	}
	return "the environment " + name
}

func checkStateKey(key string) error {
	if err := state.CheckKey(key); err != nil {
		return usageError{err}
	}
	return nil
}

func listState(ctx context.Context, out io.Writer, dir string, o stateOptions) error {
	p, err := openState(dir, o)
	if err != nil {
		return err
	}
	values, err := state.List(ctx, p.dir, p.only)
	if err != nil {
		return err
	}
	if o.json {
		return writeJSON(out, map[string][]state.Value{"values": values})
	}
	if len(values) == 0 {
		_, _ = fmt.Fprintf(out, "No values in the state of %s (%s)\n", projectName(p.root), p.dir)
		return nil
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "ENVIRONMENT\tKEY\tTYPE\tVALUE\tUPDATED\tSET BY")
	for _, v := range values {
		environment, by := v.Environment, v.Path
		if environment == "" {
			environment = "-"
		}
		if v.RunID == "" {
			by = "by hand"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", environment, v.Key, v.Type, shortValue(v.Text()), v.Updated.Local().Format(time.DateTime), by)
	}
	return w.Flush()
}

// shortValue is a value in one line of a table.
func shortValue(text string) string {
	const most = 60
	text = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, text)
	if r := []rune(text); len(r) > most {
		return string(r[:most-1]) + "…"
	}
	return text
}

func getState(ctx context.Context, out io.Writer, key, dir string, o stateOptions) error {
	if err := checkStateKey(key); err != nil {
		return err
	}
	p, err := openState(dir, o)
	if err != nil {
		return err
	}
	v, ok, err := state.Lookup(ctx, p.dir, p.environment, key)
	switch {
	case err != nil:
		return err
	case !ok:
		return fmt.Errorf("%s has no value for %s", key, forEnvironment(p.environment))
	case o.json:
		return writeJSON(out, v)
	}
	_, err = fmt.Fprintln(out, v.Text())
	return err
}

func setState(ctx context.Context, out io.Writer, key, text, dir string, o stateOptions, now time.Time) error {
	if err := checkStateKey(key); err != nil {
		return err
	}
	typ := model.ValueType(o.typ)
	if o.typ != "" && !typ.Valid() {
		return usageError{fmt.Errorf("invalid --type %q (string, int, decimal, float, bool, date, datetime or json)", o.typ)}
	}
	p, err := openState(dir, o)
	if err != nil {
		return err
	}
	if err := p.checkEnvironment(p.environment); err != nil {
		return err
	}
	if o.typ == "" {
		old, _, err := state.Lookup(ctx, p.dir, p.environment, key)
		if err != nil {
			return err
		}
		typ = model.ValueType(old.Type) // of a new one: string
	}
	value, err := typ.Parse(text)
	if err != nil {
		if o.typ == "" {
			return fmt.Errorf("%w; the present value has the type %s, give another one with --type", err, typ)
		}
		return err
	}
	v, err := state.NewValue(p.environment, key, value, now)
	if err != nil {
		return err
	}
	if err := state.Put(ctx, p.dir, []state.Value{v}); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "%s is set to %s (%s) for %s\n", key, shortValue(v.Text()), v.Type, forEnvironment(p.environment))
	return nil
}

func deleteState(ctx context.Context, out io.Writer, key, dir string, o stateOptions) error {
	if err := checkStateKey(key); err != nil {
		return err
	}
	p, err := openState(dir, o)
	if err != nil {
		return err
	}
	ok, err := state.Delete(ctx, p.dir, p.environment, key)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s has no value for %s", key, forEnvironment(p.environment))
	}
	_, _ = fmt.Fprintf(out, "%s is deleted for %s\n", key, forEnvironment(p.environment))
	return nil
}

func exportState(ctx context.Context, out io.Writer, dir string, o stateOptions) error {
	p, err := openState(dir, o)
	if err != nil {
		return err
	}
	values, err := state.List(ctx, p.dir, p.only)
	if err != nil {
		return err
	}
	if o.output == "" {
		return state.Export(out, values)
	}
	var b strings.Builder
	if err := state.Export(&b, values); err != nil {
		return err
	}
	if err := atomicfile.Write(o.output, []byte(b.String())); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "%s written to %s\n", countValues(len(values)), o.output)
	return nil
}

func importState(cmd *cobra.Command, file, dir string, o stateOptions) error {
	p, err := openState(dir, o)
	if err != nil {
		return err
	}
	in := cmd.InOrStdin()
	if file != "-" {
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		in = f
	}
	text, err := textenc.Decoder(in, "") // also UTF-16, as > writes it in Windows PowerShell
	if err != nil {
		return err
	}
	values, err := state.Import(text)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if p.only != nil {
		values = slices.DeleteFunc(values, func(v state.Value) bool { return v.Environment != *p.only })
	}
	if len(values) == 0 {
		return errors.New("the file has no values to import")
	}
	for _, v := range values {
		if err := p.checkEnvironment(v.Environment); err != nil {
			return fmt.Errorf("%s: %w; nothing was imported, choose one with --environment", v.Key, err)
		}
	}
	if err := state.Put(cmd.Context(), p.dir, values); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s imported into %s\n", countValues(len(values)), projectName(p.root))
	return nil
}

func countValues(n int) string {
	if n == 1 {
		return "1 value"
	}
	return fmt.Sprintf("%d values", n)
}

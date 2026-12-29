package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/triggers"
)

func newTriggersCommand() *cobra.Command {
	var env string
	cmd := &cobra.Command{
		Use:   "triggers [project-dir]",
		Short: "List the triggers of a project with their next time",
		Long: "Lists the triggers of the project in project-dir (or the current directory) – the files\n" +
			"*" + model.TriggerEnding + " anywhere in it – with their schedule, target and the next time they start a run.\n" +
			"Triggers start runs only while \"runnel serve\" runs. With --environment, it shows the triggers as\n" +
			"on a server started with it: those of other environments are inactive. Problems of trigger files are\n" +
			"reported like by \"runnel validate\"; exit code 1 if there are any, 2 if no project was found\n" +
			"or the command line is invalid.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			root, err := findProject(dir)
			if err != nil {
				return notChecked(err)
			}
			if env != "" {
				if err := checkEnvironment(root, env); err != nil {
					return notChecked(err)
				}
			}
			list, problems := triggers.Load(displayPath(root), userSecrets(), env)
			out := cmd.OutOrStdout()
			for _, p := range problems {
				_, _ = fmt.Fprintln(out, formatDiagnostic(p))
			}
			if len(list) == 0 {
				_, _ = fmt.Fprintf(out, "No triggers in %s\n", displayPath(root))
			} else {
				now := time.Now()
				tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "NAME\tTYPE\tSCHEDULE\tTARGET\tNEXT")
				for _, t := range list {
					info := triggers.InfoOf(t, time.Time{}, nil)
					next := "disabled"
					switch {
					case !t.IsEnabled():
					case triggers.InactiveReason(t, env) != "":
						next = "inactive (environment " + t.Environment + ")"
					case t.Type == model.TriggerAfter:
						next = "when the run ends"
					case t.Type == model.TriggerFile:
						next = "on new files"
					case t.Type == model.TriggerMail:
						next = "on new mails"
					case t.Type == model.TriggerHTTP:
						next = "on request"
					default:
						next = t.Next(now).Format("2006-01-02 15:04 MST")
					}
					schedule := info.Schedule
					if info.Timezone != "" {
						schedule += " (" + info.Timezone + ")"
					}
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", t.Name, t.Type, schedule, t.TargetText(), next)
				}
				_ = tw.Flush()
			}
			if problems.HasErrors() {
				return errExitCode(1)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&env, "environment", "", "show the triggers as on a server with this environment (runnel serve --environment)")
	return cmd
}

// checkEnvironment reports an error if the project in root has no environment env.
func checkEnvironment(root, env string) error {
	p, err := model.LoadProject(root)
	if p == nil {
		return err
	}
	if p.Environments[env] == nil {
		return fmt.Errorf("environment %q not found (available: %s)", env, strings.Join(p.EnvironmentNames(), ", "))
	}
	return nil
}

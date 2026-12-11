package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/runnelhq/runnel/internal/secretstore"
	"github.com/runnelhq/runnel/internal/vars"
	"github.com/runnelhq/runnel/internal/winsvc"
)

type secretCopyOptions struct {
	toService bool
	overwrite bool
	json      bool
}

func newSecretCopyCommand() *cobra.Command {
	var o secretCopyOptions
	cmd := &cobra.Command{
		Use:   "copy --to-service [NAME...] [project-dir]",
		Short: "Copy secrets of a project from the store of the user to that of the Windows service",
		Long: "Copies secrets of the project in project-dir (or the current directory) from the local store of\n" +
			"the user to the store of the Windows service on this computer (as administrator), so that they need\n" +
			"not be typed again with \"secret set --service\". Without NAME, every secret the user has set for the\n" +
			"project is copied. The last argument is the project folder if it is a folder.\n\n" +
			"Each value is decrypted and encrypted anew for the store of the service, bound to the project and\n" +
			"its name; it is never shown. A secret already set for the service is skipped unless --overwrite is\n" +
			"given. If " + secretstore.MasterKeyEnv + " is set, it is the key of both stores (the service then needs\n" +
			"it too); without it, the store of the service uses its own key protected by DPAPI.\n\n" +
			"There is no way back: values of the service are not copied to stores of users.\n\n" +
			"Exit codes: 0 done, 1 a named secret is not set for the user, 2 nothing could be copied (invalid\n" +
			"arguments, no rights, no project).",
		Example: "  runnel secret copy --to-service\n" +
			"  runnel secret copy --to-service erp-password sftp-key D:\\flows\n" +
			"  runnel secret copy --to-service --overwrite erp-password",
		RunE: func(cmd *cobra.Command, args []string) error {
			if !o.toService {
				return usageError{errors.New("--to-service is required (the only direction: from the store of the user to that of the service)")}
			}
			names, dir, err := secretCopyArgs(args)
			if err != nil {
				return err
			}
			dst, _, err := secretStore(true)
			if err != nil {
				return notChecked(err)
			}
			return copySecrets(cmd.OutOrStdout(), names, dir, o, secretstore.User, dst, func() error {
				return winsvc.PrepareSecretsDir(dst.Dir)
			}, time.Now())
		},
	}
	cmd.Flags().BoolVar(&o.toService, "to-service", false, "copy to the store of the Windows service (needs administrator rights)")
	cmd.Flags().BoolVar(&o.overwrite, "overwrite", false, "replace secrets already set for the service")
	cmd.Flags().BoolVar(&o.json, "json", false, "print the result as JSON")
	return cmd
}

// secretCopyArgs splits the arguments into names of secrets and the project folder: the
// last argument, if it is a folder.
func secretCopyArgs(args []string) (names []string, dir string, err error) {
	dir = "."
	if n := len(args); n > 0 {
		if info, err := os.Stat(args[n-1]); err == nil && info.IsDir() {
			dir, args = args[n-1], args[:n-1]
		}
	}
	seen := map[string]bool{}
	for _, name := range args {
		if !vars.ValidSecretName(name) {
			return nil, "", usageError{fmt.Errorf("invalid secret name %q (letters, digits, ., - and _)", name)}
		}
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	return names, dir, nil
}

// copySecrets copies secrets of the project in dir from the store of src to dst;
// prepare makes the folder of dst (for the service: as administrator).
func copySecrets(out io.Writer, names []string, dir string, o secretCopyOptions, src secretstore.Source, dst *secretstore.Store, prepare func() error, now time.Time) error {
	root, err := findProject(dir)
	if err != nil {
		return notChecked(err)
	}
	user, err := src()
	if err != nil {
		return notChecked(err)
	}
	if names == nil {
		list, err := user.List(root)
		if err != nil {
			return notChecked(err)
		}
		if len(list) == 0 {
			return printCopyResults(out, root, nil, o)
		}
	}
	if err := prepare(); err != nil {
		return notChecked(fmt.Errorf("%w (run the console as administrator)", err))
	}
	res, err := secretstore.Copy(user, dst, root, names, o.overwrite, now)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			err = fmt.Errorf("%w (run the console as administrator)", err)
		}
		if len(res) > 0 {
			_ = printCopyResults(out, root, res, o)
		}
		return notChecked(err)
	}
	return printCopyResults(out, root, res, o)
}

// printCopyResults prints the state of each secret; exit code 1 if one is missing.
func printCopyResults(out io.Writer, root string, res []secretstore.CopyResult, o secretCopyOptions) error {
	missing := 0
	for _, r := range res {
		if r.State == secretstore.Missing {
			missing++
		}
	}
	if o.json {
		if res == nil {
			res = []secretstore.CopyResult{}
		}
		if err := writeJSON(out, map[string]any{"secrets": res}); err != nil {
			return err
		}
	} else {
		if len(res) == 0 {
			_, _ = fmt.Fprintf(out, "No secrets for the project %s in the local store of the user.\n", projectName(root))
			return nil
		}
		tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "NAME\tSTATE")
		for _, r := range res {
			state := r.State
			switch r.State {
			case secretstore.Skipped:
				state += " (already set for the service; --overwrite replaces it)"
			case secretstore.Missing:
				state += " (not set for the user)"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\n", r.Name, state)
		}
		_ = tw.Flush()
	}
	if missing > 0 {
		return errExitCode(1)
	}
	return nil
}

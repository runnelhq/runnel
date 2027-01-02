package cli

import (
	"encoding/json"

	"github.com/spf13/cobra"

	"github.com/runnelhq/runnel/internal/history"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/update"
	"github.com/runnelhq/runnel/internal/version"
)

// versionInfo is the JSON of "runnel version --json".
type versionInfo struct {
	version.Info
	// Formats tell "runnel update" whether another version can read the files of this one.
	Formats update.Formats `json:"formats"`
}

func newVersionCommand() *cobra.Command {
	var (
		short  bool
		asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print version information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			info := versionInfo{version.Get(), update.Formats{History: history.Format(), State: state.Format}}
			switch {
			case asJSON:
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(info)
			case short:
				cmd.Println(info.Version)
			default:
				cmd.Println(info.String())
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&short, "short", false, "print only the version number")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print version information as JSON")
	cmd.MarkFlagsMutuallyExclusive("short", "json")
	return cmd
}

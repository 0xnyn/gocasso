package cli

import (
	"encoding/json"
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/version"
)

// buildInfo is what version --json prints. Scripts read it: fields are only
// added.
type buildInfo struct {
	Version  string `json:"version"`
	Commit   string `json:"commit"`
	Date     string `json:"date"`
	Go       string `json:"go"`
	Platform string `json:"platform"`
	// Tags are the build tags, Layouts the layout engines, the default first.
	Tags    []string `json:"tags"`
	Layouts []string `json:"layouts"`
}

func newVersionCommand() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print the version, commit and commit date",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			v := version.Get()
			text := fmt.Sprintf("gocasso %s\ncommit: %s\ndate: %s\ngo: %s\nplatform: %s\n",
				v.Version, v.Commit, v.Date, v.GoVersion, v.Platform)
			if asJSON {
				data, err := json.MarshalIndent(buildInfo{
					Version: v.Version, Commit: v.Commit, Date: v.Date, Go: v.GoVersion, Platform: v.Platform,
					Tags: buildTags(), Layouts: engine.Layouts(),
				}, "", "  ")
				if err != nil {
					return fmt.Errorf("print version: %w", err)
				}
				text = string(data) + "\n"
			}
			if _, err := fmt.Fprint(cmd.OutOrStdout(), text); err != nil {
				return fmt.Errorf("print version: %w", err)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON, with the build tags and layout engines of this binary")
	return cmd
}

// buildTags returns the tags that this binary was built with; not nil, for JSON.
func buildTags() []string {
	tags := []string{}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "-tags" && s.Value != "" {
				tags = append(tags, strings.Split(s.Value, ",")...)
			}
		}
	}
	return tags
}

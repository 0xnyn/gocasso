package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/version"
)

const doctorLong = `doctor shows what gocasso finds on this machine: the engine it would plan with
and why, other programs that some options need, its folders, what is in the
binary, and which settings the environment has. For each cloud it says whether a
login seems to be set up, without showing or trying it. It uses no network.

It exits with 1 if something keeps gocasso from working as it is set up, such as
an engine that was asked for and is not there, a version that is not supported,
or no place for temporary files. What only some runs need is noted if it is
missing, but is no problem.`

func newDoctorCommand() *cobra.Command {
	var choice string
	cmd := &cobra.Command{
		Use:     "doctor",
		Short:   "Show which engine, tools and folders gocasso would use",
		Long:    doctorLong,
		Example: "  gocasso doctor\n  gocasso doctor --engine tofu",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if choice != "" && !slices.Contains([]string{"auto", "terraform", "tofu"}, strings.ToLower(choice)) {
				return &usageError{fmt.Errorf("unknown engine %q; there are auto, terraform, tofu", choice)}
			}
			workDir, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("find the current folder: %w", err)
			}
			opt := engine.OptionsFrom(os.Environ(), workDir)
			opt.Ingest.Engine = choice
			found := engine.Examine(cmd.Context(), opt)
			if err := cmd.Context().Err(); err != nil {
				return err
			}
			v := version.Get()
			text, problems := doctorText(found)
			text = fmt.Sprintf("gocasso %s (%s, %s, %s)\n", v.Version, v.Commit, v.Platform, v.GoVersion) + text
			if _, err := io.WriteString(cmd.OutOrStdout(), text); err != nil {
				return fmt.Errorf("print findings: %w", err)
			}
			switch problems {
			case 0:
				return nil
			case 1:
				return fmt.Errorf("there is 1 problem")
			}
			return fmt.Errorf("there are %d problems", problems)
		},
	}
	cmd.Flags().StringVar(&choice, "engine", "", "`program` that you want to plan with: auto, terraform, tofu")
	return cmd
}

func doctorText(found []engine.Finding) (text string, problems int) {
	var b strings.Builder
	section := ""
	for _, f := range found {
		if f.Section != section {
			section = f.Section
			b.WriteString("\n" + section + "\n")
		}
		mark := "ok     "
		switch f.Status {
		case engine.StatusOK:
		case engine.StatusNote:
			mark = "-      "
		case engine.StatusProblem:
			mark = "PROBLEM"
			problems++
		}
		fmt.Fprintf(&b, "  %s  %s: %s\n", mark, f.Name, strings.ReplaceAll(strings.TrimSpace(f.Text), "\n", "\n           "))
	}
	return b.String(), problems
}

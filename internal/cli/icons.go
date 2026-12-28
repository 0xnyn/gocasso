package cli

import (
	_ "embed" // for the notices
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/icons"
)

// notices is section 1 of THIRD_PARTY_NOTICES.md, which tools/docgen copies
// here, because go:embed cannot reach the top folder.
//
//go:embed notices_gen.md
var notices string

func newIconsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "icons",
		Short: "Show the terms of the embedded icons",
		Args:  knownCommand,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(&cobra.Command{
		Use:     "licenses",
		Aliases: []string{"licences"},
		Short:   "Print origin and terms of the icons and fonts in this binary",
		Long: `licenses prints where the icons and fonts in this binary come from and which terms
they are under. gocasso's own licence does not cover them.`,
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if _, err := io.WriteString(cmd.OutOrStdout(), licenceText(icons.HasEmbedded())); err != nil {
				return fmt.Errorf("print licences: %w", err)
			}
			return nil
		},
	})
	return cmd
}

func licenceText(images bool) string {
	if !images {
		return "This binary has no icons. It has the font Liberation Sans:\n\n" + icons.FontLicence()
	}
	return notices
}

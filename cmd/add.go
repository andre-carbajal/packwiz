package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

// URLHandler matches provider URLs and delegates `packwiz add <URL>` to that provider.
type URLHandler struct {
	Name  string
	Match func(rawURL string) bool
	Run   func(cmd *cobra.Command, args []string) error
}

var urlHandlers []URLHandler

// RegisterURLHandler registers a URL matcher and install handler for `packwiz add`.
func RegisterURLHandler(name string, match func(rawURL string) bool, run func(cmd *cobra.Command, args []string) error) {
	urlHandlers = append(urlHandlers, URLHandler{
		Name:  name,
		Match: match,
		Run:   run,
	})
}

func dispatchURLAdd(command *cobra.Command, rawURL string) error {
	for _, h := range urlHandlers {
		if h.Match != nil && h.Match(rawURL) {
			return h.Run(command, []string{rawURL})
		}
	}
	return fmt.Errorf("unrecognized URL %q; use 'packwiz curseforge add', 'packwiz modrinth add', 'packwiz github add', or 'packwiz url add <name> <url>'", rawURL)
}

// addCmd represents the top-level add command
var addCmd = &cobra.Command{
	Use:     "add <URL>",
	Short:   "Add a project from a CurseForge, Modrinth, or GitHub URL",
	Long:    "Add a project by automatically detecting the provider from a CurseForge, Modrinth, or GitHub URL.\nFor slugs, search terms, provider-specific flags, or direct download links, use 'packwiz curseforge add', 'packwiz modrinth add', 'packwiz github add', or 'packwiz url add <name> <url>'.",
	Aliases: []string{"install", "get"},
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return dispatchURLAdd(cmd, args[0])
	},
}

func init() {
	rootCmd.AddCommand(addCmd)
}

package cmd

import (
	"fmt"
	"sort"

	"github.com/andre-carbajal/packwiz/core"
	"github.com/skratchdot/open-golang/open"
	"github.com/spf13/cobra"
)

// OpenerFunc resolves the browser URL for a mod managed by a specific provider.
type OpenerFunc func(mod core.Mod, pack core.Pack) (string, error)

var openers = make(map[string]OpenerFunc)

// RegisterOpener registers a provider-specific project page URL resolver for `packwiz open`.
func RegisterOpener(provider string, fn OpenerFunc) {
	openers[provider] = fn
}

func resolveModOpenURL(mod core.Mod, pack core.Pack) (string, error) {
	if mod.UpdateSource != "" {
		if _, hasMeta := mod.Update[mod.UpdateSource]; hasMeta {
			if fn, ok := openers[mod.UpdateSource]; ok {
				return fn(mod, pack)
			}
		}
	}

	if source, err := mod.PrimaryUpdateSource(); err == nil {
		if fn, ok := openers[source]; ok {
			return fn(mod, pack)
		}
	}

	if len(mod.Update) > 0 {
		providers := make([]string, 0, len(mod.Update))
		for provider := range mod.Update {
			providers = append(providers, provider)
		}
		sort.Strings(providers)
		for _, provider := range providers {
			if fn, ok := openers[provider]; ok {
				return fn(mod, pack)
			}
		}
	}

	if mod.Download.URL != "" {
		return mod.Download.URL, nil
	}

	if mod.Name != "" {
		return "", fmt.Errorf("no project page URL available for %s", mod.Name)
	}
	return "", fmt.Errorf("no project page URL available for this file")
}

// openCmd represents the top-level open command
var openCmd = &cobra.Command{
	Use:     "open [name]",
	Short:   "Open the project page for a file in your browser",
	Aliases: []string{"doc"},
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("Loading modpack...")
		pack, err := core.LoadPack()
		if err != nil {
			return fmt.Errorf("failed to load modpack: %w", err)
		}
		index, err := pack.LoadIndex()
		if err != nil {
			return fmt.Errorf("failed to load index: %w", err)
		}
		resolvedMod, ok := index.FindMod(args[0])
		if !ok {
			// TODO: should this auto-refresh?
			return fmt.Errorf("can't find this file; run packwiz refresh and use the .pw.toml filename (defaults to the project slug)")
		}
		modData, err := core.LoadMod(resolvedMod)
		if err != nil {
			return fmt.Errorf("failed to load mod metadata: %w", err)
		}
		pageURL, err := resolveModOpenURL(modData, pack)
		if err != nil {
			return err
		}
		fmt.Println("Opening browser...")
		if err := open.Start(pageURL); err != nil {
			fmt.Println("Opening page failed, direct link:")
			fmt.Println(pageURL)
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(openCmd)
}

package cmd

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/andre-carbajal/packwiz/core"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// listCmd represents the list command
var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List all the mods in the modpack",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {

		// Load pack
		pack, err := core.LoadPack()
		if err != nil {
			return fmt.Errorf("failed to load modpack: %w", err)
		}

		// Load index
		index, err := pack.LoadIndex()
		if err != nil {
			return fmt.Errorf("failed to load index: %w", err)
		}

		// Load mods
		mods, err := index.LoadAllMods()
		if err != nil {
			return fmt.Errorf("failed to load mod metadata: %w", err)
		}

		// Filter mods by side
		if side := strings.TrimSpace(viper.GetString("list.side")); side != "" {
			if side != core.UniversalSide && side != core.ServerSide && side != core.ClientSide {
				return fmt.Errorf("invalid side %q, must be one of client, server, or both (default)", side)
			}

			i := 0
			for _, mod := range mods {
				if mod.Side == side || mod.Side == core.EmptySide || mod.Side == core.UniversalSide || side == core.UniversalSide {
					mods[i] = mod
					i++
				}
			}
			mods = mods[:i]
		}

		mods, err = filterModsByPinStatus(mods, viper.GetBool("list.pinned"), viper.GetBool("list.unpinned"))
		if err != nil {
			return err
		}

		sort.Slice(mods, func(i, j int) bool {
			return strings.ToLower(mods[i].Name) < strings.ToLower(mods[j].Name)
		})

		// Print mods
		for _, mod := range mods {
			fmt.Println(formatListItem(mod, viper.GetBool("list.version"), viper.GetBool("list.slug"), viper.GetBool("list.provider")))
		}
		return nil
	},
}

// FormatListItem formats a single mod entry for the list command.
func FormatListItem(mod *core.Mod, showVersion, showSlug, showProvider bool) string {
	return formatListItem(mod, showVersion, showSlug, showProvider)
}

func formatListItem(mod *core.Mod, showVersion, showSlug, showProvider bool) string {
	output := mod.Name
	if showSlug {
		metaPath := mod.GetFilePath()
		if metaPath == "" {
			output = ""
		} else {
			output = filepath.Base(metaPath)
			output = strings.TrimSuffix(output, core.MetaExtension)
			output = strings.TrimSuffix(output, core.MetaExtensionOld)
		}
	}
	if showVersion && output != "" {
		output = fmt.Sprintf("%s (%s)", output, mod.FileName)
	}
	if !showProvider {
		return output
	}

	return fmt.Sprintf("%s: %s", detectModProvider(mod), output)
}

func detectModProvider(mod *core.Mod) string {
	switch mod.UpdateSource {
	case "modrinth":
		return "Modrinth"
	case "curseforge":
		return "CurseForge"
	case "github":
		return "GitHub"
	}

	if _, ok := mod.Update["modrinth"]; ok {
		return "Modrinth"
	}
	if _, ok := mod.Update["curseforge"]; ok {
		return "CurseForge"
	}
	if _, ok := mod.Update["github"]; ok {
		return "GitHub"
	}

	if mod.Download.Mode == core.ModeCF {
		return "CurseForge"
	}
	if strings.Contains(mod.Download.URL, "cdn.modrinth.com") {
		return "Modrinth"
	}
	if strings.TrimSpace(mod.Download.URL) != "" {
		return "URL"
	}
	return "Unknown"
}

func filterModsByPinStatus(mods []*core.Mod, showPinned, showUnpinned bool) ([]*core.Mod, error) {
	if showPinned && showUnpinned {
		return nil, errors.New("Cannot specify both --pinned and --unpinned flags")
	}
	if !showPinned && !showUnpinned {
		return mods, nil
	}

	filtered := make([]*core.Mod, 0, len(mods))
	for _, mod := range mods {
		if (showPinned && mod.Pin) || (showUnpinned && !mod.Pin) {
			filtered = append(filtered, mod)
		}
	}
	return filtered, nil
}

func init() {
	rootCmd.AddCommand(listCmd)

	listCmd.Flags().BoolP("version", "v", false, "Print name and version")
	_ = viper.BindPFlag("list.version", listCmd.Flags().Lookup("version"))
	listCmd.Flags().StringP("side", "s", "", "Filter mods by side (e.g., client or server)")
	_ = viper.BindPFlag("list.side", listCmd.Flags().Lookup("side"))
	listCmd.Flags().Bool("pinned", false, "Show only pinned mods")
	_ = viper.BindPFlag("list.pinned", listCmd.Flags().Lookup("pinned"))
	listCmd.Flags().Bool("unpinned", false, "Show only unpinned mods")
	_ = viper.BindPFlag("list.unpinned", listCmd.Flags().Lookup("unpinned"))
	listCmd.MarkFlagsMutuallyExclusive("pinned", "unpinned")
	listCmd.Flags().BoolP("slug", "g", false, "List as slugs (file ids)")
	_ = viper.BindPFlag("list.slug", listCmd.Flags().Lookup("slug"))
	listCmd.Flags().BoolP("provider", "p", false, "List with mod provider")
	_ = viper.BindPFlag("list.provider", listCmd.Flags().Lookup("provider"))
}

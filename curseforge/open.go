package curseforge

import (
	"fmt"
	"strconv"

	"github.com/andre-carbajal/packwiz/cmd"
	"github.com/andre-carbajal/packwiz/core"
	"github.com/skratchdot/open-golang/open"
	"github.com/spf13/cobra"
)

func curseforgeProjectURL(mod core.Mod, _ core.Pack) (string, error) {
	updateData, ok := mod.GetParsedUpdateData("curseforge")
	if !ok {
		return "", fmt.Errorf("can't find CurseForge update metadata for this file")
	}
	cfData, ok := updateData.(cfUpdateData)
	if !ok {
		return "", fmt.Errorf("invalid CurseForge update metadata for this file")
	}
	return "https://www.curseforge.com/projects/" + strconv.FormatUint(uint64(cfData.ProjectID), 10), nil
}

// openCmd represents the open command
var openCmd = &cobra.Command{
	Use:        "open [name]",
	Short:      "Open the project page for a CurseForge file in your browser",
	Deprecated: "use 'packwiz open' instead",
	Aliases:    []string{"doc"},
	Args:       cobra.ExactArgs(1),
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
		url, err := curseforgeProjectURL(modData, pack)
		if err != nil {
			return err
		}
		fmt.Println("Opening browser...")
		err = open.Start(url)
		if err != nil {
			fmt.Println("Opening page failed, direct link:")
			fmt.Println(url)
		}
		return nil
	},
}

func init() {
	curseforgeCmd.AddCommand(openCmd)
	cmd.RegisterOpener("curseforge", curseforgeProjectURL)
}

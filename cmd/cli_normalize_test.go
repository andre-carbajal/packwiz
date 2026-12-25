package cmd_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andre-carbajal/packwiz/cmd"
	"github.com/andre-carbajal/packwiz/core"
	_ "github.com/andre-carbajal/packwiz/curseforge"
	_ "github.com/andre-carbajal/packwiz/migrate"
	"github.com/andre-carbajal/packwiz/modrinth"
	_ "github.com/andre-carbajal/packwiz/settings"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

func resetFlags(fs *pflag.FlagSet) {
	fs.VisitAll(func(f *pflag.Flag) {
		_ = f.Value.Set(f.DefValue)
		f.Changed = false
	})
}

func findSubcommand(t *testing.T, path ...string) *cobra.Command {
	t.Helper()
	found, remaining, err := cmd.RootCmd().Find(path)
	if err != nil {
		t.Fatalf("failed to find command %v: %v", path, err)
	}
	if len(remaining) != 0 {
		t.Fatalf("command %v had unexpected remaining args %v", path, remaining)
	}
	return found
}

func TestListFormatVersionSlugAndProvider(t *testing.T) {
	mrMod := &core.Mod{
		Name:     "Sodium",
		FileName: "sodium-0.5.8.jar",
		Download: core.ModDownload{URL: "https://cdn.modrinth.com/data/AANobbMI/versions/1234/sodium-0.5.8.jar"},
		Update:   map[string]map[string]any{"modrinth": {"mod-id": "AANobbMI"}},
	}
	mrMod.SetMetaPath(filepath.Join("mods", "sodium"+core.MetaExtension))

	cfMod := &core.Mod{
		Name:     "JEI",
		FileName: "jei-15.2.0.jar",
		Download: core.ModDownload{Mode: core.ModeCF},
		Update:   map[string]map[string]any{"curseforge": {"project-id": 238222}},
	}
	cfMod.SetMetaPath(filepath.Join("mods", "jei"+core.MetaExtension))

	ghMod := &core.Mod{
		Name:     "Custom GH Mod",
		FileName: "custom-gh-1.0.0.jar",
		Download: core.ModDownload{URL: "https://github.com/owner/repo/releases/download/v1.0.0/custom-gh-1.0.0.jar"},
		Update:   map[string]map[string]any{"github": {"slug": "owner/repo"}},
	}
	ghMod.SetMetaPath(filepath.Join("mods", "custom-gh"+core.MetaExtension))

	urlMod := &core.Mod{
		Name:     "Direct URL Mod",
		FileName: "direct-1.0.jar",
		Download: core.ModDownload{URL: "https://example.com/mods/direct-1.0.jar", Mode: core.ModeURL},
	}
	urlMod.SetMetaPath(filepath.Join("mods", "direct-url"+core.MetaExtension))

	dualMod := &core.Mod{
		Name:         "Dual Mod",
		FileName:     "dual-1.0.jar",
		UpdateSource: "curseforge",
		Update: map[string]map[string]any{
			"modrinth":   {"mod-id": "abc"},
			"curseforge": {"project-id": 123},
		},
	}
	dualMod.SetMetaPath(filepath.Join("mods", "dual"+core.MetaExtension))

	cases := []struct {
		name         string
		mod          *core.Mod
		showVersion  bool
		showSlug     bool
		showProvider bool
		want         string
	}{
		{
			name:         "modrinth version + slug + provider",
			mod:          mrMod,
			showVersion:  true,
			showSlug:     true,
			showProvider: true,
			want:         "Modrinth: sodium (sodium-0.5.8.jar)",
		},
		{
			name:         "curseforge version + slug + provider",
			mod:          cfMod,
			showVersion:  true,
			showSlug:     true,
			showProvider: true,
			want:         "CurseForge: jei (jei-15.2.0.jar)",
		},
		{
			name:         "github version + slug + provider",
			mod:          ghMod,
			showVersion:  true,
			showSlug:     true,
			showProvider: true,
			want:         "GitHub: custom-gh (custom-gh-1.0.0.jar)",
		},
		{
			name:         "url version + slug + provider",
			mod:          urlMod,
			showVersion:  true,
			showSlug:     true,
			showProvider: true,
			want:         "URL: direct-url (direct-1.0.jar)",
		},
		{
			name:         "version + slug without provider",
			mod:          mrMod,
			showVersion:  true,
			showSlug:     true,
			showProvider: false,
			want:         "sodium (sodium-0.5.8.jar)",
		},
		{
			name:         "primary update source takes precedence",
			mod:          dualMod,
			showProvider: true,
			want:         "CurseForge: Dual Mod",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := cmd.FormatListItem(tc.mod, tc.showVersion, tc.showSlug, tc.showProvider)
			if got != tc.want {
				t.Errorf("FormatListItem() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInitLoaderVersionAndLatestResolution(t *testing.T) {
	initCmd := findSubcommand(t, "init")

	t.Cleanup(func() {
		resetFlags(initCmd.Flags())
		viper.Set("init.loader-version", "")
		viper.Set("init.loader-latest", false)
		viper.Set("init.fabric-version", "")
		viper.Set("init.fabric-latest", false)
	})

	// Verify deprecated per-loader flags are marked deprecated
	for _, loader := range core.ModLoaders {
		vf := initCmd.Flags().Lookup(loader.Name + "-version")
		if vf == nil || vf.Deprecated == "" {
			t.Errorf("expected --%s-version to exist and be marked deprecated", loader.Name)
		}
		lf := initCmd.Flags().Lookup(loader.Name + "-latest")
		if lf == nil || lf.Deprecated == "" {
			t.Errorf("expected --%s-latest to exist and be marked deprecated", loader.Name)
		}
	}

	existing := &core.Pack{
		Versions: map[string]string{
			"minecraft": "1.20.1",
			"fabric":    "0.15.11",
		},
	}

	t.Run("generic --loader-version flag", func(t *testing.T) {
		resetFlags(initCmd.Flags())
		if err := initCmd.Flags().Parse([]string{"--loader-version", "0.16.0"}); err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		ver, latest := cmd.ResolveInitLoaderVersion(initCmd, "fabric", existing)
		if ver != "0.16.0" || latest {
			t.Errorf("got (%q, %v), want (%q, false)", ver, latest, "0.16.0")
		}
	})

	t.Run("generic --loader-latest flag overrides existing pack version", func(t *testing.T) {
		resetFlags(initCmd.Flags())
		if err := initCmd.Flags().Parse([]string{"--loader-latest"}); err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		ver, latest := cmd.ResolveInitLoaderVersion(initCmd, "fabric", existing)
		if ver != "" || !latest {
			t.Errorf("got (%q, %v), want (\"\", true)", ver, latest)
		}
	})

	t.Run("legacy --fabric-version flag still resolves", func(t *testing.T) {
		resetFlags(initCmd.Flags())
		if err := initCmd.Flags().Parse([]string{"--fabric-version", "0.16.2"}); err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		ver, latest := cmd.ResolveInitLoaderVersion(initCmd, "fabric", existing)
		if ver != "0.16.2" || latest {
			t.Errorf("got (%q, %v), want (%q, false)", ver, latest, "0.16.2")
		}
	})

	t.Run("legacy --fabric-latest flag still resolves", func(t *testing.T) {
		resetFlags(initCmd.Flags())
		if err := initCmd.Flags().Parse([]string{"--fabric-latest"}); err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		ver, latest := cmd.ResolveInitLoaderVersion(initCmd, "fabric", existing)
		if ver != "" || !latest {
			t.Errorf("got (%q, %v), want (\"\", true)", ver, latest)
		}
	})

	t.Run("falls back to existing pack version when no flags set", func(t *testing.T) {
		resetFlags(initCmd.Flags())
		ver, latest := cmd.ResolveInitLoaderVersion(initCmd, "fabric", existing)
		if ver != "0.15.11" || latest {
			t.Errorf("got (%q, %v), want (%q, false)", ver, latest, "0.15.11")
		}
	})

	t.Run("name, author, version bound to viper", func(t *testing.T) {
		resetFlags(initCmd.Flags())
		if err := initCmd.Flags().Parse([]string{"--name", "TestPack", "--author", "Tester", "--version", "2.0.0"}); err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		if got := viper.GetString("init.name"); got != "TestPack" {
			t.Errorf("init.name = %q, want TestPack", got)
		}
		if got := viper.GetString("init.author"); got != "Tester" {
			t.Errorf("init.author = %q, want Tester", got)
		}
		if got := viper.GetString("init.version"); got != "2.0.0" {
			t.Errorf("init.version = %q, want 2.0.0", got)
		}
	})
}

func TestAcceptableVersionsMutualExclusion(t *testing.T) {
	root := cmd.RootCmd()
	avCmd := findSubcommand(t, "settings", "acceptable-versions")

	t.Cleanup(func() {
		resetFlags(avCmd.Flags())
		root.SetArgs(nil)
		root.SetOut(nil)
		root.SetErr(nil)
	})

	if avCmd.Use != "acceptable-versions [versions]" {
		t.Errorf("Use = %q, want %q", avCmd.Use, "acceptable-versions [versions]")
	}
	if strings.Contains(avCmd.Short, "seperated") || strings.Contains(avCmd.Long, "seperated") {
		t.Errorf("found typo 'seperated' in acceptable-versions help text")
	}

	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs([]string{"settings", "acceptable-versions", "--add", "--remove", "1.20.1"})

	err := root.Execute()
	if err == nil {
		t.Fatal("expected error when passing both --add and --remove, got nil")
	}
	if !strings.Contains(err.Error(), "add") || !strings.Contains(err.Error(), "remove") {
		t.Errorf("expected mutual exclusion error mentioning add and remove, got: %v", err)
	}
}

func TestModrinthExportRestrictDomainsFlags(t *testing.T) {
	exportCmd := findSubcommand(t, "modrinth", "export")

	t.Cleanup(func() {
		resetFlags(exportCmd.Flags())
		viper.Set("modrinth.export.restrict-domains", true)
	})

	if f := exportCmd.Flags().Lookup("restrict-domains"); f == nil {
		t.Fatal("expected --restrict-domains flag to be registered")
	}
	legacyFlag := exportCmd.Flags().Lookup("restrictDomains")
	if legacyFlag == nil || legacyFlag.Deprecated == "" {
		t.Fatal("expected --restrictDomains flag to be registered and marked deprecated")
	}

	t.Run("default is true", func(t *testing.T) {
		resetFlags(exportCmd.Flags())
		if !modrinth.ShouldRestrictDomains(exportCmd) {
			t.Error("expected default restrict-domains to be true")
		}
	})

	t.Run("kebab-case --restrict-domains=false", func(t *testing.T) {
		resetFlags(exportCmd.Flags())
		if err := exportCmd.Flags().Parse([]string{"--restrict-domains=false"}); err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		if modrinth.ShouldRestrictDomains(exportCmd) {
			t.Error("expected --restrict-domains=false to resolve to false")
		}
	})

	t.Run("deprecated --restrictDomains=false", func(t *testing.T) {
		resetFlags(exportCmd.Flags())
		if err := exportCmd.Flags().Parse([]string{"--restrictDomains=false"}); err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		if modrinth.ShouldRestrictDomains(exportCmd) {
			t.Error("expected --restrictDomains=false to resolve to false")
		}
	})

	t.Run("legacy viper key modrinth.export.restrictDomains", func(t *testing.T) {
		resetFlags(exportCmd.Flags())
		viper.Set("modrinth.export.restrictDomains", false)
		if modrinth.ShouldRestrictDomains(exportCmd) {
			t.Error("expected legacy viper key modrinth.export.restrictDomains=false to resolve to false")
		}
		viper.Set("modrinth.export.restrictDomains", true)
	})
}

func TestCommandMetadataNormalization(t *testing.T) {
	if !cmd.RootCmd().SilenceUsage {
		t.Error("expected rootCmd.SilenceUsage to be true")
	}

	checks := []struct {
		path      []string
		wantUse   string
		wantShort string
	}{
		{path: []string{"pin"}, wantUse: "pin [name]"},
		{path: []string{"unpin"}, wantUse: "unpin [name]"},
		{path: []string{"remove"}, wantUse: "remove [name]"},
		{path: []string{"migrate"}, wantUse: "migrate", wantShort: "Migrate your Minecraft and loader versions to newer versions"},
		{path: []string{"migrate", "minecraft"}, wantUse: "minecraft [version]", wantShort: "Migrate your Minecraft version to a newer version"},
		{path: []string{"migrate", "loader"}, wantUse: "loader [version|latest|recommended]", wantShort: "Migrate your modloader version to a newer version"},
		{path: []string{"modrinth"}, wantUse: "modrinth", wantShort: "Manage Modrinth-based mods"},
		{path: []string{"curseforge"}, wantUse: "curseforge", wantShort: "Manage CurseForge-based mods"},
	}

	for _, tc := range checks {
		c := findSubcommand(t, tc.path...)
		if c.Use != tc.wantUse {
			t.Errorf("command %v Use = %q, want %q", tc.path, c.Use, tc.wantUse)
		}
		if tc.wantShort != "" && c.Short != tc.wantShort {
			t.Errorf("command %v Short = %q, want %q", tc.path, c.Short, tc.wantShort)
		}
	}
}

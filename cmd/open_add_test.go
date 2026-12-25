package cmd

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/andre-carbajal/packwiz/core"
	"github.com/spf13/cobra"
)

func TestDispatchURLAdd(t *testing.T) {
	origHandlers := urlHandlers
	t.Cleanup(func() {
		urlHandlers = origHandlers
	})
	urlHandlers = nil

	var calledProvider string
	var calledArgs []string

	RegisterURLHandler(
		"modrinth",
		func(rawURL string) bool { return strings.Contains(rawURL, "modrinth.com") },
		func(_ *cobra.Command, args []string) error {
			calledProvider = "modrinth"
			calledArgs = args
			return nil
		},
	)
	RegisterURLHandler(
		"curseforge",
		func(rawURL string) bool { return strings.Contains(rawURL, "curseforge.com") },
		func(_ *cobra.Command, args []string) error {
			calledProvider = "curseforge"
			calledArgs = args
			return nil
		},
	)
	RegisterURLHandler(
		"github",
		func(rawURL string) bool { return strings.Contains(rawURL, "github.com") },
		func(_ *cobra.Command, args []string) error {
			calledProvider = "github"
			calledArgs = args
			return errors.New("simulated github error")
		},
	)

	t.Run("routes matching modrinth URL", func(t *testing.T) {
		calledProvider = ""
		calledArgs = nil
		target := "https://modrinth.com/mod/sodium"
		if err := dispatchURLAdd(addCmd, target); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if calledProvider != "modrinth" {
			t.Errorf("provider = %q, want %q", calledProvider, "modrinth")
		}
		if !slices.Equal(calledArgs, []string{target}) {
			t.Errorf("args = %v, want [%q]", calledArgs, target)
		}
	})

	t.Run("routes matching curseforge URL", func(t *testing.T) {
		calledProvider = ""
		calledArgs = nil
		target := "https://www.curseforge.com/minecraft/mc-mods/jei"
		if err := dispatchURLAdd(addCmd, target); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if calledProvider != "curseforge" {
			t.Errorf("provider = %q, want %q", calledProvider, "curseforge")
		}
		if !slices.Equal(calledArgs, []string{target}) {
			t.Errorf("args = %v, want [%q]", calledArgs, target)
		}
	})

	t.Run("propagates handler error", func(t *testing.T) {
		calledProvider = ""
		calledArgs = nil
		target := "https://github.com/owner/repo"
		err := dispatchURLAdd(addCmd, target)
		if err == nil || !strings.Contains(err.Error(), "simulated github error") {
			t.Fatalf("err = %v, want simulated github error", err)
		}
		if calledProvider != "github" {
			t.Errorf("provider = %q, want %q", calledProvider, "github")
		}
	})

	t.Run("returns helpful error for unknown URL", func(t *testing.T) {
		err := dispatchURLAdd(addCmd, "https://example.com/some-mod.jar")
		if err == nil {
			t.Fatal("expected error for unrecognized URL, got nil")
		}
		for _, want := range []string{"curseforge add", "modrinth add", "github add", "url add"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q should mention %q", err.Error(), want)
			}
		}
	})
}

func TestAddCmdDefinition(t *testing.T) {
	if !slices.Contains(addCmd.Aliases, "install") || !slices.Contains(addCmd.Aliases, "get") {
		t.Errorf("addCmd aliases = %v, want install and get", addCmd.Aliases)
	}
	if err := addCmd.Args(addCmd, []string{}); err == nil {
		t.Error("addCmd should reject 0 arguments")
	}
	if err := addCmd.Args(addCmd, []string{"https://modrinth.com/mod/sodium"}); err != nil {
		t.Errorf("addCmd should accept 1 argument, got %v", err)
	}
	if err := addCmd.Args(addCmd, []string{"a", "b"}); err == nil {
		t.Error("addCmd should reject 2 arguments")
	}
}

func TestResolveModOpenURL(t *testing.T) {
	origOpeners := openers
	t.Cleanup(func() {
		openers = origOpeners
	})
	openers = make(map[string]OpenerFunc)

	RegisterOpener("modrinth", func(mod core.Mod, _ core.Pack) (string, error) {
		id, _ := mod.Update["modrinth"]["mod-id"].(string)
		return "https://modrinth.com/project/" + id, nil
	})
	RegisterOpener("curseforge", func(mod core.Mod, _ core.Pack) (string, error) {
		id, _ := mod.Update["curseforge"]["project-id"].(string)
		return "https://www.curseforge.com/projects/" + id, nil
	})
	RegisterOpener("broken", func(_ core.Mod, _ core.Pack) (string, error) {
		return "", errors.New("missing metadata")
	})

	t.Run("resolves single registered provider", func(t *testing.T) {
		mod := core.Mod{
			Name: "Sodium",
			Update: map[string]map[string]any{
				"modrinth": {"mod-id": "AANobbMI"},
			},
		}
		got, err := resolveModOpenURL(mod, core.Pack{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "https://modrinth.com/project/AANobbMI"
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("prefers UpdateSource when multiple providers exist", func(t *testing.T) {
		mod := core.Mod{
			Name:         "Dual Mod",
			UpdateSource: "modrinth",
			Update: map[string]map[string]any{
				"curseforge": {"project-id": "12345"},
				"modrinth":   {"mod-id": "abc123"},
			},
		}
		got, err := resolveModOpenURL(mod, core.Pack{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "https://modrinth.com/project/abc123"
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("falls back deterministically when UpdateSource is unset", func(t *testing.T) {
		mod := core.Mod{
			Name: "Dual Mod",
			Update: map[string]map[string]any{
				"curseforge": {"project-id": "12345"},
				"modrinth":   {"mod-id": "abc123"},
			},
		}
		got, err := resolveModOpenURL(mod, core.Pack{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "https://www.curseforge.com/projects/12345"
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("falls back to download URL when no update provider exists", func(t *testing.T) {
		mod := core.Mod{
			Name:     "External Mod",
			Download: core.ModDownload{URL: "https://example.com/mod.jar"},
		}
		got, err := resolveModOpenURL(mod, core.Pack{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "https://example.com/mod.jar" {
			t.Errorf("got %q, want %q", got, "https://example.com/mod.jar")
		}
	})

	t.Run("propagates opener error", func(t *testing.T) {
		mod := core.Mod{
			Name: "Broken Mod",
			Update: map[string]map[string]any{
				"broken": {},
			},
		}
		_, err := resolveModOpenURL(mod, core.Pack{})
		if err == nil || !strings.Contains(err.Error(), "missing metadata") {
			t.Fatalf("err = %v, want missing metadata", err)
		}
	})

	t.Run("returns error when no URL is available", func(t *testing.T) {
		mod := core.Mod{Name: "Local Mod"}
		_, err := resolveModOpenURL(mod, core.Pack{})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}

func TestOpenCmdDefinition(t *testing.T) {
	if !slices.Contains(openCmd.Aliases, "doc") {
		t.Errorf("openCmd aliases = %v, want doc", openCmd.Aliases)
	}
	if err := openCmd.Args(openCmd, []string{}); err == nil {
		t.Error("openCmd should reject 0 arguments")
	}
	if err := openCmd.Args(openCmd, []string{"sodium"}); err != nil {
		t.Errorf("openCmd should accept 1 argument, got %v", err)
	}
	if err := openCmd.Args(openCmd, []string{"a", "b"}); err == nil {
		t.Error("openCmd should reject 2 arguments")
	}
}

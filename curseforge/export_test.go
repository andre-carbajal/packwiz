package curseforge

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/andre-carbajal/packwiz/core"
	_ "github.com/andre-carbajal/packwiz/modrinth"
	"github.com/jarcoal/httpmock"
	"github.com/spf13/viper"
)

func cfExportFixture(t *testing.T, linked bool) (string, string) {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	values := map[string]any{"pack-file": filepath.Join(root, "pack.toml"), "cache.directory": t.TempDir(), "curseforge.export.output": filepath.Join(t.TempDir(), "pack.zip"), "curseforge.export.side": "both"}
	for key, value := range values {
		old := viper.Get(key)
		viper.Set(key, value)
		t.Cleanup(func() { viper.Set(key, old) })
	}
	for path, data := range map[string]string{"pack.toml": "name = 'Link Test'\nversion = '1.0'\npack-format = 'packwiz:1.1.0'\n[index]\nfile = 'index.toml'\nhash-format = 'sha256'\n[versions]\nminecraft = '1.20.1'\nfabric = '0.16.0'\n", "index.toml": "hash-format = 'sha256'\n"} {
		if err := os.WriteFile(path, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir("config", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("config/example.txt", []byte("local config"), 0644); err != nil {
		t.Fatal(err)
	}
	mod := core.Mod{Name: "Example", FileName: "file.jar", UpdateSource: "modrinth", Download: core.ModDownload{URL: "https://cdn.modrinth.com/data/Project1/versions/Version1/file.jar", HashFormat: "sha512", Hash: cfTestIdentity("artifact").Hashes["sha512"]}, Update: map[string]map[string]any{"modrinth": {"mod-id": "Project1", "version": "Version1"}}}
	if linked {
		mod.Update["curseforge"] = map[string]any{"project-id": uint32(1), "file-id": uint32(10)}
	}
	mod.SetMetaPath(filepath.Join(root, "mods", "example.pw.toml"))
	if _, _, err := mod.Write(); err != nil {
		t.Fatal(err)
	}
	return mod.GetFilePath(), viper.GetString("curseforge.export.output")
}

func TestCurseForgeExportUsesNativeReference(t *testing.T) {
	metaPath, output := cfExportFixture(t, true)
	before, _ := os.ReadFile(metaPath)
	if err := exportCmd.RunE(exportCmd, nil); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(metaPath)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("export changed primary metadata")
	}
	zr, err := zip.OpenReader(output)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var manifest struct {
		Files []struct{ ProjectID, FileID uint32 }
	}
	foundConfig := false
	for _, file := range zr.File {
		if strings.HasSuffix(file.Name, ".jar") {
			t.Fatalf("linked JAR in overrides: %s", file.Name)
		}
		if file.Name == "overrides/config/example.txt" {
			foundConfig = true
		}
		if file.Name == "manifest.json" {
			r, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			err = json.NewDecoder(r).Decode(&manifest)
			r.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if !foundConfig || len(manifest.Files) != 1 || manifest.Files[0].ProjectID != 1 || manifest.Files[0].FileID != 10 {
		t.Fatalf("wrong manifest/config: %+v", manifest)
	}
}

func TestCurseForgeExportBundlesOverrides(t *testing.T) {
	_, output := cfExportFixture(t, false)
	if err := os.WriteFile(output, []byte("keep me"), 0644); err != nil {
		t.Fatal(err)
	}
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	httpmock.RegisterResponder("GET", "https://cdn.modrinth.com/data/Project1/versions/Version1/file.jar", httpmock.NewStringResponder(503, "failed"))
	if err := exportCmd.RunE(exportCmd, nil); err == nil {
		t.Fatal("download should fail")
	}
	kept, _ := os.ReadFile(output)
	if string(kept) != "keep me" {
		t.Fatal("download failure overwrote output")
	}
	httpmock.RegisterResponder("GET", "https://cdn.modrinth.com/data/Project1/versions/Version1/file.jar", httpmock.NewStringResponder(200, "artifact"))
	if err := exportCmd.RunE(exportCmd, nil); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(output)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, file := range zr.File {
		if file.Name == "overrides/mods/file.jar" {
			return
		}
	}
	t.Fatal("override not bundled")
}

func makeCFTestPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func readCFZipEntries(t *testing.T, zipPath string) map[string][]byte {
	t.Helper()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	entries := make(map[string][]byte, len(zr.File))
	for _, file := range zr.File {
		rc, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, readErr := io.ReadAll(rc)
		closeErr := rc.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		if closeErr != nil {
			t.Fatal(closeErr)
		}
		entries[file.Name] = data
	}
	return entries
}

func TestCurseForgeExportServerIconBySide(t *testing.T) {
	for _, tc := range []struct {
		side     string
		wantIcon bool
	}{
		{side: core.ServerSide, wantIcon: true},
		{side: core.UniversalSide, wantIcon: true},
		{side: core.ClientSide, wantIcon: false},
	} {
		t.Run(tc.side, func(t *testing.T) {
			_, output := cfExportFixture(t, true)
			viper.Set("curseforge.export.side", tc.side)
			if err := os.WriteFile("icon.png", makeCFTestPNG(t, 128, 128, color.NRGBA{R: 50, G: 150, B: 200, A: 255}), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := exportCmd.RunE(exportCmd, nil); err != nil {
				t.Fatal(err)
			}
			entries := readCFZipEntries(t, output)
			data, exists := entries["overrides/server-icon.png"]
			if exists != tc.wantIcon {
				t.Fatalf("overrides/server-icon.png exists = %v, want %v", exists, tc.wantIcon)
			}
			if tc.wantIcon {
				img, format, err := image.Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatalf("decode server-icon.png: %v", err)
				}
				if format != "png" || img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
					t.Fatalf("server-icon.png = %s %dx%d, want png 64x64", format, img.Bounds().Dx(), img.Bounds().Dy())
				}
			}
		})
	}
}

func TestCurseForgeExportPreservesExistingServerIcon(t *testing.T) {
	_, output := cfExportFixture(t, true)
	viper.Set("curseforge.export.side", core.ServerSide)
	if err := os.WriteFile("icon.png", makeCFTestPNG(t, 128, 128, color.NRGBA{R: 10, G: 20, B: 30, A: 255}), 0o644); err != nil {
		t.Fatal(err)
	}
	existing := makeCFTestPNG(t, 64, 64, color.NRGBA{R: 255, G: 0, B: 128, A: 255})
	if err := os.WriteFile("server-icon.png", existing, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := exportCmd.RunE(exportCmd, nil); err != nil {
		t.Fatal(err)
	}
	entries := readCFZipEntries(t, output)
	if !bytes.Equal(entries["overrides/server-icon.png"], existing) {
		t.Fatal("existing server-icon.png was overwritten")
	}
}

func TestCurseForgeExportNonImageIconDoesNotFail(t *testing.T) {
	_, output := cfExportFixture(t, true)
	viper.Set("curseforge.export.side", core.ServerSide)
	if err := os.WriteFile("icon.png", []byte("not-an-image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := exportCmd.RunE(exportCmd, nil); err != nil {
		t.Fatalf("export failed on non-image icon.png: %v", err)
	}
	entries := readCFZipEntries(t, output)
	if _, exists := entries["overrides/server-icon.png"]; exists {
		t.Fatal("unexpected overrides/server-icon.png for non-image icon.png")
	}
}

package modrinth

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"testing"

	"github.com/andre-carbajal/packwiz/core"
	"github.com/jarcoal/httpmock"
)

func makeMRTestPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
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

func readMRZipEntries(t *testing.T, zipPath string) map[string][]byte {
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

func setupMRExportWithMock(t *testing.T) string {
	t.Helper()
	identity := mrTestIdentity("artifact")
	mod := core.Mod{
		Name:     "External",
		FileName: "external.jar",
		Download: core.ModDownload{
			URL:        "https://outside.test/file.jar",
			HashFormat: "sha512",
			Hash:       identity.Hashes["sha512"],
		},
	}
	_, output := mrExportFixture(t, &mod)
	httpmock.Activate()
	t.Cleanup(httpmock.DeactivateAndReset)
	httpmock.RegisterResponder("GET", mod.Download.URL, httpmock.NewStringResponder(200, "artifact"))
	return output
}

func TestModrinthExportServerIconFromIconPNG(t *testing.T) {
	t.Run("64x64 PNG preserved as-is", func(t *testing.T) {
		output := setupMRExportWithMock(t)
		icon := makeMRTestPNG(t, 64, 64, color.NRGBA{R: 30, G: 60, B: 90, A: 255})
		if err := os.WriteFile("icon.png", icon, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := exportCmd.RunE(exportCmd, nil); err != nil {
			t.Fatal(err)
		}
		entries := readMRZipEntries(t, output)
		got, exists := entries["server-overrides/server-icon.png"]
		if !exists {
			t.Fatal("missing server-overrides/server-icon.png")
		}
		if !bytes.Equal(got, icon) {
			t.Fatal("64x64 PNG was not preserved as-is")
		}
	})

	t.Run("128x128 PNG resized to 64x64", func(t *testing.T) {
		output := setupMRExportWithMock(t)
		icon := makeMRTestPNG(t, 128, 128, color.NRGBA{R: 200, G: 80, B: 40, A: 255})
		if err := os.WriteFile("icon.png", icon, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := exportCmd.RunE(exportCmd, nil); err != nil {
			t.Fatal(err)
		}
		entries := readMRZipEntries(t, output)
		got, exists := entries["server-overrides/server-icon.png"]
		if !exists {
			t.Fatal("missing server-overrides/server-icon.png")
		}
		img, format, err := image.Decode(bytes.NewReader(got))
		if err != nil {
			t.Fatalf("decode server-icon.png: %v", err)
		}
		if format != "png" || img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
			t.Fatalf("server-icon.png = %s %dx%d, want png 64x64", format, img.Bounds().Dx(), img.Bounds().Dy())
		}
	})
}

func TestModrinthExportPreservesExistingServerIcon(t *testing.T) {
	output := setupMRExportWithMock(t)
	if err := os.WriteFile("icon.png", makeMRTestPNG(t, 128, 128, color.NRGBA{R: 1, G: 2, B: 3, A: 255}), 0o644); err != nil {
		t.Fatal(err)
	}
	existing := makeMRTestPNG(t, 64, 64, color.NRGBA{R: 250, G: 200, B: 100, A: 255})
	if err := os.WriteFile("server-icon.png", existing, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := exportCmd.RunE(exportCmd, nil); err != nil {
		t.Fatal(err)
	}
	entries := readMRZipEntries(t, output)
	if !bytes.Equal(entries["overrides/server-icon.png"], existing) {
		t.Fatal("existing overrides/server-icon.png was modified or missing")
	}
	if _, exists := entries["server-overrides/server-icon.png"]; exists {
		t.Fatal("generated server-overrides/server-icon.png despite existing overrides/server-icon.png")
	}
}

func TestModrinthExportNonImageIconDoesNotFail(t *testing.T) {
	output := setupMRExportWithMock(t)
	if err := os.WriteFile("icon.png", []byte("icon-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := exportCmd.RunE(exportCmd, nil); err != nil {
		t.Fatalf("export failed on non-image icon.png: %v", err)
	}
	entries := readMRZipEntries(t, output)
	if _, exists := entries["server-overrides/server-icon.png"]; exists {
		t.Fatal("unexpected server-overrides/server-icon.png for non-image icon.png")
	}
}

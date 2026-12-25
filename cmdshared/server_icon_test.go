package cmdshared

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/andre-carbajal/packwiz/core"
)

func makeTestPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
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

func makeTestJPEG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func readZipEntries(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	entries := make(map[string][]byte, len(reader.File))
	for _, f := range reader.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, readErr := io.ReadAll(rc)
		closeErr := rc.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		if closeErr != nil {
			t.Fatal(closeErr)
		}
		entries[f.Name] = b
	}
	return entries
}

func TestGenerateServerIconPreserves64x64PNG(t *testing.T) {
	src := makeTestPNG(t, 64, 64, color.NRGBA{R: 12, G: 34, B: 56, A: 255})
	got, err := GenerateServerIcon(src)
	if err != nil {
		t.Fatalf("GenerateServerIcon: %v", err)
	}
	if !bytes.Equal(got, src) {
		t.Fatal("64x64 PNG bytes were modified instead of preserved as-is")
	}
}

func TestGenerateServerIconResizesImages(t *testing.T) {
	cases := []struct {
		name string
		src  []byte
		want color.NRGBA
	}{
		{
			name: "downscale 128x128 PNG",
			src:  makeTestPNG(t, 128, 128, color.NRGBA{R: 200, G: 100, B: 50, A: 255}),
			want: color.NRGBA{R: 200, G: 100, B: 50, A: 255},
		},
		{
			name: "upscale 32x32 PNG",
			src:  makeTestPNG(t, 32, 32, color.NRGBA{R: 40, G: 180, B: 220, A: 200}),
			want: color.NRGBA{R: 40, G: 180, B: 220, A: 200},
		},
		{
			name: "JPEG 64x64 converted to PNG",
			src:  makeTestJPEG(t, 64, 64, color.RGBA{R: 10, G: 200, B: 30, A: 255}),
		},
		{
			name: "JPEG 128x96 resized to 64x64 PNG",
			src:  makeTestJPEG(t, 128, 96, color.RGBA{R: 120, G: 60, B: 180, A: 255}),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := GenerateServerIcon(tc.src)
			if err != nil {
				t.Fatalf("GenerateServerIcon: %v", err)
			}
			img, format, err := image.Decode(bytes.NewReader(got))
			if err != nil {
				t.Fatalf("decode result: %v", err)
			}
			if format != "png" {
				t.Fatalf("format = %q, want png", format)
			}
			if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
				t.Fatalf("dimensions = %dx%d, want 64x64", img.Bounds().Dx(), img.Bounds().Dy())
			}
			if tc.want.A != 0 {
				gotColor := color.NRGBAModel.Convert(img.At(32, 32)).(color.NRGBA)
				if gotColor != tc.want {
					t.Errorf("center pixel = %+v, want %+v", gotColor, tc.want)
				}
			}
		})
	}
}

func TestGenerateServerIconRejectsInvalidInput(t *testing.T) {
	if _, err := GenerateServerIcon([]byte("icon-bytes")); err == nil {
		t.Fatal("expected error for non-image bytes")
	}

	valid := makeTestPNG(t, 64, 64, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
	truncated := valid[:len(valid)/2]
	if _, err := GenerateServerIcon(truncated); err == nil {
		t.Fatal("expected error for truncated 64x64 PNG")
	}
}

func TestAddOverridesServerIconFromUnindexedDiskIconAndPreservation(t *testing.T) {
	t.Run("unindexed icon.png on disk generates server-icon.png", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "index.toml"), []byte("hash-format = \"sha256\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "icon.png"), makeTestPNG(t, 128, 128, color.NRGBA{R: 1, G: 2, B: 3, A: 255}), 0o644); err != nil {
			t.Fatal(err)
		}
		index, err := core.LoadIndex(filepath.Join(root, "index.toml"))
		if err != nil {
			t.Fatal(err)
		}

		var archive bytes.Buffer
		w := zip.NewWriter(&archive)
		if err := AddModrinthOverrides(&index, w); err != nil {
			t.Fatalf("AddModrinthOverrides: %v", err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		entries := readZipEntries(t, archive.Bytes())
		data, ok := entries["server-overrides/server-icon.png"]
		if !ok {
			t.Fatalf("missing server-overrides/server-icon.png in %v", entries)
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || format != "png" || cfg.Width != 64 || cfg.Height != 64 {
			t.Fatalf("unexpected server-icon.png: format=%q %dx%d err=%v", format, cfg.Width, cfg.Height, err)
		}
	})

	t.Run("stored server-overrides/server-icon.png is not overwritten", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "index.toml"), []byte("hash-format = \"sha256\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "icon.png"), makeTestPNG(t, 64, 64, color.NRGBA{R: 1, G: 2, B: 3, A: 255}), 0o644); err != nil {
			t.Fatal(err)
		}
		storedIcon := filepath.Join(root, core.MRPackOverrideStorageDir, "server-overrides", "server-icon.png")
		if err := os.MkdirAll(filepath.Dir(storedIcon), 0o755); err != nil {
			t.Fatal(err)
		}
		custom := makeTestPNG(t, 64, 64, color.NRGBA{R: 99, G: 88, B: 77, A: 255})
		if err := os.WriteFile(storedIcon, custom, 0o644); err != nil {
			t.Fatal(err)
		}
		index, err := core.LoadIndex(filepath.Join(root, "index.toml"))
		if err != nil {
			t.Fatal(err)
		}

		var archive bytes.Buffer
		w := zip.NewWriter(&archive)
		if err := AddModrinthOverrides(&index, w); err != nil {
			t.Fatalf("AddModrinthOverrides: %v", err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		entries := readZipEntries(t, archive.Bytes())
		if !bytes.Equal(entries["server-overrides/server-icon.png"], custom) {
			t.Fatal("existing server-overrides/server-icon.png was overwritten")
		}
	})
}

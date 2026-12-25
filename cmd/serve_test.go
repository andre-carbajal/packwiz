package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andre-carbajal/packwiz/core"
	"github.com/spf13/viper"
)

func TestServeBindsLoopbackByDefault(t *testing.T) {
	flag := serveCmd.Flags().Lookup("host")
	if flag == nil {
		t.Fatal("serve --host flag is missing")
	}
	if flag.DefValue != "127.0.0.1" {
		t.Fatalf("serve --host default = %q, want 127.0.0.1", flag.DefValue)
	}
	if got := serveAddress(flag.DefValue, "8080"); got != "127.0.0.1:8080" {
		t.Fatalf("default serve address = %q, want 127.0.0.1:8080", got)
	}
}

func TestServeCanBindExplicitExternalHost(t *testing.T) {
	if got := serveAddress("0.0.0.0", "8080"); got != "0.0.0.0:8080" {
		t.Fatalf("explicit serve address = %q, want 0.0.0.0:8080", got)
	}
}

func setupTestPack(t *testing.T, packFileName, indexFile string) (packDir, packPath string, pack core.Pack, index core.Index) {
	t.Helper()

	packDir = t.TempDir()
	packPath = filepath.Join(packDir, packFileName)

	var indexPath string
	if filepath.IsAbs(indexFile) {
		indexPath = indexFile
	} else {
		indexPath = filepath.Join(packDir, filepath.FromSlash(indexFile))
	}
	if err := os.MkdirAll(filepath.Dir(indexPath), 0o755); err != nil {
		t.Fatalf("mkdir index dir: %v", err)
	}

	indexDir := filepath.Dir(indexPath)
	modDir := filepath.Join(indexDir, "mods")
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		t.Fatalf("mkdir mods dir: %v", err)
	}

	modPath := filepath.Join(modDir, "example.txt")
	if err := os.WriteFile(modPath, []byte("hello modpack\n"), 0o644); err != nil {
		t.Fatalf("write mod file: %v", err)
	}

	indexContent := "hash-format = \"sha256\"\n\n[[files]]\nfile = \"mods/example.txt\"\nhash = \"abc123\"\n"
	if err := os.WriteFile(indexPath, []byte(indexContent), 0o644); err != nil {
		t.Fatalf("write index file: %v", err)
	}

	packContent := "name = \"Test Pack\"\npack-format = \"packwiz:1.1.0\"\n\n[index]\nfile = \"" + filepath.ToSlash(indexFile) + "\"\nhash-format = \"sha256\"\n\n[versions]\nminecraft = \"1.20.1\"\n"
	if err := os.WriteFile(packPath, []byte(packContent), 0o644); err != nil {
		t.Fatalf("write pack file: %v", err)
	}

	prevPackFile := viper.GetString("pack-file")
	prevNoInternalHashes := viper.GetBool("no-internal-hashes")
	viper.Set("pack-file", packPath)
	viper.Set("no-internal-hashes", false)
	t.Cleanup(func() {
		viper.Set("pack-file", prevPackFile)
		viper.Set("no-internal-hashes", prevNoInternalHashes)
	})

	var err error
	pack, err = core.LoadPack()
	if err != nil {
		t.Fatalf("LoadPack: %v", err)
	}
	index, err = pack.LoadIndex()
	if err != nil {
		t.Fatalf("LoadIndex: %v", err)
	}

	return packDir, packPath, pack, index
}

func TestServeGetAndHead(t *testing.T) {
	_, packPath, pack, index := setupTestPack(t, "custom-pack.toml", "index.toml")

	srv, err := newPackServer(pack, index, packPath, "127.0.0.1", "9090", false)
	if err != nil {
		t.Fatalf("newPackServer: %v", err)
	}

	paths := []struct {
		urlPath     string
		wantSubstr  string
		checkModHdr bool
	}{
		{"/", "http://127.0.0.1:9090/custom-pack.toml", false},
		{"/custom-pack.toml", `name = "Test Pack"`, true},
		{"/index.toml", `file = "mods/example.txt"`, true},
		{"/mods/example.txt", "hello modpack", true},
	}

	for _, tc := range paths {
		t.Run("GET "+tc.urlPath, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, tc.urlPath, nil)
			srv.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", tc.urlPath, rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, tc.wantSubstr) {
				t.Fatalf("GET %s body = %q, want substring %q", tc.urlPath, body, tc.wantSubstr)
			}
			if rec.Header().Get("Content-Length") == "" {
				t.Fatalf("GET %s missing Content-Length header", tc.urlPath)
			}
			if tc.checkModHdr && rec.Header().Get("Last-Modified") == "" {
				t.Fatalf("GET %s missing Last-Modified header", tc.urlPath)
			}
		})

		t.Run("HEAD "+tc.urlPath, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodHead, tc.urlPath, nil)
			srv.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("HEAD %s status = %d, want 200", tc.urlPath, rec.Code)
			}
			if rec.Body.Len() != 0 {
				t.Fatalf("HEAD %s returned non-empty body (%d bytes)", tc.urlPath, rec.Body.Len())
			}
			if rec.Header().Get("Content-Length") == "" {
				t.Fatalf("HEAD %s missing Content-Length header", tc.urlPath)
			}
		})
	}

	t.Run("If-Modified-Since returns 304", func(t *testing.T) {
		rec1 := httptest.NewRecorder()
		srv.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/mods/example.txt", nil))
		lastMod := rec1.Header().Get("Last-Modified")
		if lastMod == "" {
			t.Fatal("missing Last-Modified header")
		}

		rec2 := httptest.NewRecorder()
		req2 := httptest.NewRequest(http.MethodGet, "/mods/example.txt", nil)
		req2.Header.Set("If-Modified-Since", lastMod)
		srv.ServeHTTP(rec2, req2)

		if rec2.Code != http.StatusNotModified {
			t.Fatalf("If-Modified-Since status = %d, want 304", rec2.Code)
		}
	})

	t.Run("Range returns 206", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/mods/example.txt", nil)
		req.Header.Set("Range", "bytes=0-4")
		srv.ServeHTTP(rec, req)

		if rec.Code != http.StatusPartialContent {
			t.Fatalf("Range status = %d, want 206", rec.Code)
		}
		if rec.Body.String() != "hello" {
			t.Fatalf("Range body = %q, want %q", rec.Body.String(), "hello")
		}
	})
}

func TestServeIndexPageDisplayHost(t *testing.T) {
	_, packPath, pack, index := setupTestPack(t, "pack.toml", "index.toml")

	cases := []struct {
		host     string
		wantHost string
	}{
		{"", "localhost"},
		{"0.0.0.0", "localhost"},
		{"::", "localhost"},
		{"127.0.0.1", "127.0.0.1"},
		{"::1", "[::1]"},
		{"192.168.1.10", "192.168.1.10"},
	}

	for _, tc := range cases {
		srv, err := newPackServer(pack, index, packPath, tc.host, "8080", false)
		if err != nil {
			t.Fatalf("newPackServer(%q): %v", tc.host, err)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		wantURL := "http://" + tc.wantHost + ":8080/pack.toml"
		if !strings.Contains(rec.Body.String(), wantURL) {
			t.Fatalf("host %q: index page missing %q", tc.host, wantURL)
		}
	}
}

func TestServeIndexFilePaths(t *testing.T) {
	t.Run("subdirectory index", func(t *testing.T) {
		_, packPath, pack, index := setupTestPack(t, "pack.toml", "meta/index.toml")
		srv, err := newPackServer(pack, index, packPath, "127.0.0.1", "8080", false)
		if err != nil {
			t.Fatalf("newPackServer: %v", err)
		}

		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/meta/index.toml", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /meta/index.toml status = %d, want 200", rec.Code)
		}

		recMod := httptest.NewRecorder()
		srv.ServeHTTP(recMod, httptest.NewRequest(http.MethodGet, "/meta/mods/example.txt", nil))
		if recMod.Code != http.StatusOK {
			t.Fatalf("GET /meta/mods/example.txt status = %d, want 200", recMod.Code)
		}
	})

	t.Run("absolute index inside packServeDir", func(t *testing.T) {
		packDir := t.TempDir()
		absIndex := filepath.Join(packDir, "sub", "index.toml")
		if err := os.MkdirAll(filepath.Dir(absIndex), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(absIndex, []byte("hash-format = \"sha256\"\n"), 0o644); err != nil {
			t.Fatalf("write index: %v", err)
		}
		packPath := filepath.Join(packDir, "pack.toml")
		packContent := "name = \"Abs\"\npack-format = \"packwiz:1.1.0\"\n\n[index]\nfile = \"" + filepath.ToSlash(absIndex) + "\"\nhash-format = \"sha256\"\n"
		if err := os.WriteFile(packPath, []byte(packContent), 0o644); err != nil {
			t.Fatalf("write pack: %v", err)
		}

		prevPackFile := viper.GetString("pack-file")
		viper.Set("pack-file", packPath)
		t.Cleanup(func() { viper.Set("pack-file", prevPackFile) })

		pack, err := core.LoadPack()
		if err != nil {
			t.Fatalf("LoadPack: %v", err)
		}
		index, err := pack.LoadIndex()
		if err != nil {
			t.Fatalf("LoadIndex: %v", err)
		}

		srv, err := newPackServer(pack, index, packPath, "127.0.0.1", "8080", false)
		if err != nil {
			t.Fatalf("newPackServer: %v", err)
		}

		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sub/index.toml", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /sub/index.toml status = %d, want 200", rec.Code)
		}
	})
}

func TestServeUnindexedAndPathTraversal(t *testing.T) {
	parentDir := t.TempDir()
	secretPath := filepath.Join(parentDir, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("top secret"), 0o644); err != nil {
		t.Fatalf("write secret: %v", err)
	}

	packDir := filepath.Join(parentDir, "pack")
	if err := os.MkdirAll(filepath.Join(packDir, "mods"), 0o755); err != nil {
		t.Fatalf("mkdir pack: %v", err)
	}
	if err := os.WriteFile(filepath.Join(packDir, "mods", "example.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatalf("write mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(packDir, "unindexed.txt"), []byte("private"), 0o644); err != nil {
		t.Fatalf("write unindexed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(packDir, "index.toml"), []byte("hash-format = \"sha256\"\n\n[[files]]\nfile = \"mods/example.txt\"\nhash = \"abc\"\n"), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}
	packPath := filepath.Join(packDir, "pack.toml")
	if err := os.WriteFile(packPath, []byte("name = \"Pack\"\npack-format = \"packwiz:1.1.0\"\n\n[index]\nfile = \"index.toml\"\nhash-format = \"sha256\"\n"), 0o644); err != nil {
		t.Fatalf("write pack: %v", err)
	}

	prevPackFile := viper.GetString("pack-file")
	viper.Set("pack-file", packPath)
	t.Cleanup(func() { viper.Set("pack-file", prevPackFile) })

	pack, err := core.LoadPack()
	if err != nil {
		t.Fatalf("LoadPack: %v", err)
	}
	index, err := pack.LoadIndex()
	if err != nil {
		t.Fatalf("LoadIndex: %v", err)
	}
	srv, err := newPackServer(pack, index, packPath, "127.0.0.1", "8080", false)
	if err != nil {
		t.Fatalf("newPackServer: %v", err)
	}

	for _, p := range []string{"/unindexed.txt", "/../secret.txt", "/mods/../../secret.txt", "/.."} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404 (body=%q)", p, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "top secret") {
			t.Fatalf("GET %s leaked secret file", p)
		}
	}
}

func TestServeMethodNotAllowed(t *testing.T) {
	packDir, packPath, pack, index := setupTestPack(t, "pack.toml", "index.toml")
	srv, err := newPackServer(pack, index, packPath, "127.0.0.1", "8080", true)
	if err != nil {
		t.Fatalf("newPackServer: %v", err)
	}

	// Set an older modtime so we can detect if refresh wrote to disk.
	past := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
	indexPath := filepath.Join(packDir, "index.toml")
	if err := os.Chtimes(packPath, past, past); err != nil {
		t.Fatalf("chtimes pack: %v", err)
	}
	if err := os.Chtimes(indexPath, past, past); err != nil {
		t.Fatalf("chtimes index: %v", err)
	}

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(method, "/pack.toml", nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s /pack.toml status = %d, want 405", method, rec.Code)
		}
		if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
			t.Fatalf("%s /pack.toml Allow = %q, want %q", method, got, "GET, HEAD")
		}
	}

	packInfo, err := os.Stat(packPath)
	if err != nil {
		t.Fatalf("stat pack: %v", err)
	}
	if !packInfo.ModTime().Equal(past) {
		t.Fatalf("pack.toml was modified by disallowed HTTP methods")
	}

	basic := newBasicServeHandler(packPath)
	rec := httptest.NewRecorder()
	basic.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/pack.toml", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("basic POST /pack.toml status = %d, want 405", rec.Code)
	}
	if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
		t.Fatalf("basic POST /pack.toml Allow = %q, want %q", got, "GET, HEAD")
	}
}

func TestServeBasicModeUsesPackServeDir(t *testing.T) {
	packDir, packPath, _, _ := setupTestPack(t, "pack.toml", "index.toml")
	if err := os.WriteFile(filepath.Join(packDir, "extra.txt"), []byte("from pack dir"), 0o644); err != nil {
		t.Fatalf("write extra: %v", err)
	}

	otherDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(otherDir, "extra.txt"), []byte("from cwd"), 0o644); err != nil {
		t.Fatalf("write cwd extra: %v", err)
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(otherDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	handler := newBasicServeHandler(packPath)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/extra.txt", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("basic GET /extra.txt status = %d, want 200", rec.Code)
	}
	if rec.Body.String() != "from pack dir" {
		t.Fatalf("basic GET /extra.txt body = %q, want %q", rec.Body.String(), "from pack dir")
	}
}

func TestServeRelIndexPathErrorReturnsHTTPError(t *testing.T) {
	_, packPath, pack, index := setupTestPack(t, "pack.toml", "index.toml")
	srv, err := newPackServer(pack, index, packPath, "127.0.0.1", "8080", false)
	if err != nil {
		t.Fatalf("newPackServer: %v", err)
	}
	// Force a relative packServeDir while index.packRoot is absolute and pack.Index.File is relative,
	// which causes index.RelIndexPath(destPath) to fail.
	srv.packServeDir = "relative-dir"

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/mods/example.txt", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("RelIndexPath error status = %d, want 400", rec.Code)
	}
}

func TestServeConcurrentRefreshRace(t *testing.T) {
	_, packPath, pack, index := setupTestPack(t, "pack.toml", "index.toml")

	srv, err := newPackServer(pack, index, packPath, "127.0.0.1", "8080", true)
	if err != nil {
		t.Fatalf("newPackServer: %v", err)
	}

	ts := httptest.NewServer(srv)
	defer ts.Close()

	client := ts.Client()
	endpoints := []string{
		"/pack.toml",
		"/index.toml",
		"/mods/example.txt",
	}

	const workers = 6
	const iterations = 10

	var wg sync.WaitGroup
	errCh := make(chan error, workers*iterations*len(endpoints))

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				ep := endpoints[(workerID+i)%len(endpoints)]
				resp, err := client.Get(ts.URL + ep)
				if err != nil {
					errCh <- err
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					errCh <- &unexpectedStatusError{endpoint: ep, status: resp.StatusCode}
					return
				}
			}
		}(w)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent request failed: %v", err)
	}
}

type unexpectedStatusError struct {
	endpoint string
	status   int
}

func (e *unexpectedStatusError) Error() string {
	return e.endpoint + " returned unexpected status " + http.StatusText(e.status)
}

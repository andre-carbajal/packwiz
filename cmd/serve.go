package cmd

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/andre-carbajal/packwiz/core"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

//go:embed serve-templates/index.html
var indexPage string

type indexPageData struct {
	Host         string
	Port         string
	PackFileName string
}

type packServer struct {
	mu           sync.RWMutex
	pack         core.Pack
	index        core.Index
	packServeDir string
	packFileName string
	refresh      bool
	indexPage    []byte
}

func newPackServer(pack core.Pack, index core.Index, packFile, host, port string, refresh bool) (*packServer, error) {
	packServeDir := filepath.Dir(packFile)
	packFileName := filepath.Base(packFile)

	t, err := template.New("index-page").Parse(indexPage)
	if err != nil {
		return nil, fmt.Errorf("failed to parse index page template: %w", err)
	}

	indexPageBuf := new(bytes.Buffer)
	err = t.Execute(indexPageBuf, indexPageData{
		Host:         serveDisplayHost(host),
		Port:         port,
		PackFileName: packFileName,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to render index page template: %w", err)
	}

	return &packServer{
		pack:         pack,
		index:        index,
		packServeDir: packServeDir,
		packFileName: packFileName,
		refresh:      refresh,
		indexPage:    indexPageBuf.Bytes(),
	}, nil
}

func allowReadOnlyMethods(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		next.ServeHTTP(w, req)
	})
}

func newBasicServeHandler(packFile string) http.Handler {
	packServeDir := filepath.Dir(packFile)
	return allowReadOnlyMethods(http.FileServer(http.Dir(packServeDir)))
}

func (s *packServer) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}

	if req.URL.Path == "/" {
		http.ServeContent(w, req, "index.html", time.Time{}, bytes.NewReader(s.indexPage))
		return
	}

	// Relative to pack.toml
	urlPath := strings.TrimPrefix(path.Clean("/"+strings.TrimPrefix(req.URL.Path, "/")), "/")
	if urlPath == "" {
		http.NotFound(w, req)
		return
	}

	destPath := filepath.Join(s.packServeDir, filepath.FromSlash(urlPath))

	if urlPath == s.packFileName { // Only need to compare name - already relative to pack.toml
		if s.refresh {
			// Get write lock to do a refresh
			s.mu.Lock()
			// Reload pack and index (might have changed on disk)
			err := doServeRefresh(&s.pack, &s.index)
			s.mu.Unlock()
			if err != nil {
				fmt.Println("Failed to refresh pack", err)
				http.Error(w, "Failed to refresh pack", http.StatusInternalServerError)
				return
			}
		}
		s.mu.RLock()
		defer s.mu.RUnlock()
	} else {
		s.mu.RLock()
		defer s.mu.RUnlock()

		indexURLPath, ok := indexFileURLPath(s.packServeDir, s.pack.Index.File)
		if !ok || urlPath != indexURLPath {
			lookupPath := destPath
			if filepath.IsAbs(s.pack.Index.File) && !filepath.IsAbs(lookupPath) {
				if absPath, err := filepath.Abs(lookupPath); err == nil {
					lookupPath = absPath
				}
			}
			// Relativisation needs to be done using filepath, as path doesn't have Rel!
			// Relative to index.toml ("pack root")
			indexRelPath, err := s.index.RelIndexPath(lookupPath)
			if err != nil {
				fmt.Println("Failed to parse path", err)
				http.Error(w, "Invalid path", http.StatusBadRequest)
				return
			}
			// Only allow indexed files
			if _, found := s.index.Files[indexRelPath]; !found {
				fmt.Printf("File not found: %s\n", destPath)
				http.NotFound(w, req)
				return
			}
		}
	}

	serveLocalFile(w, req, destPath)
}

func serveLocalFile(w http.ResponseWriter, req *http.Request, destPath string) {
	f, err := os.Open(destPath)
	if err != nil {
		fmt.Printf("Error reading file %q: %s\n", destPath, err)
		if os.IsNotExist(err) {
			http.NotFound(w, req)
		} else {
			http.Error(w, "Failed to read file", http.StatusInternalServerError)
		}
		return
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		fmt.Printf("Error reading file %q: %s\n", destPath, err)
		http.Error(w, "Failed to read file", http.StatusInternalServerError)
		return
	}
	if info.IsDir() {
		http.NotFound(w, req)
		return
	}

	http.ServeContent(w, req, info.Name(), info.ModTime(), f)
}

func indexFileURLPath(packServeDir, indexFile string) (string, bool) {
	if indexFile == "" {
		return "", false
	}

	absServeDir, err := filepath.Abs(packServeDir)
	if err != nil {
		absServeDir = filepath.Clean(packServeDir)
	}

	var fullIndexPath string
	if filepath.IsAbs(indexFile) {
		fullIndexPath = filepath.Clean(indexFile)
	} else {
		fullIndexPath = filepath.Join(absServeDir, filepath.FromSlash(indexFile))
	}

	rel, err := filepath.Rel(absServeDir, fullIndexPath)
	if err != nil {
		return "", false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func serveDisplayHost(host string) string {
	switch host {
	case "", "0.0.0.0", "::":
		return "localhost"
	default:
		if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
			return "[" + host + "]"
		}
		return host
	}
}

// serveCmd represents the serve command
var serveCmd = &cobra.Command{
	Use:     "serve",
	Short:   "Run a local development server",
	Long:    `Run a local HTTP server for development, automatically refreshing the index when it is queried`,
	Aliases: []string{"server"},
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		host := viper.GetString("serve.host")
		port := strconv.Itoa(viper.GetInt("serve.port"))
		address := serveAddress(host, port)
		packFilePath := viper.GetString("pack-file")

		mux := http.NewServeMux()
		if viper.GetBool("serve.basic") {
			mux.Handle("/", newBasicServeHandler(packFilePath))
		} else {
			fmt.Println("Loading modpack...")
			pack, err := core.LoadPack()
			if err != nil {
				return fmt.Errorf("failed to load modpack: %w", err)
			}
			index, err := pack.LoadIndex()
			if err != nil {
				return fmt.Errorf("failed to load index: %w", err)
			}

			// Force-disable no-internal-hashes mode (equiv to --build flag in refresh) for serving over HTTP
			if viper.GetBool("no-internal-hashes") {
				fmt.Println("Note: no-internal-hashes mode is set; still writing hashes for use with packwiz-installer - run packwiz refresh to remove them.")
				viper.Set("no-internal-hashes", false)
			}

			srv, err := newPackServer(pack, index, packFilePath, host, port, viper.GetBool("serve.refresh"))
			if err != nil {
				return err
			}
			mux.Handle("/", srv)
		}

		server := &http.Server{
			Addr:              address,
			Handler:           mux,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       60 * time.Second,
		}

		baseCtx := cmd.Context()
		if baseCtx == nil {
			baseCtx = context.Background()
		}
		ctx, stop := signal.NotifyContext(baseCtx, os.Interrupt, syscall.SIGTERM)
		defer stop()

		fmt.Println("Running on " + address)
		errCh := make(chan error, 1)
		go func() {
			errCh <- server.ListenAndServe()
		}()

		select {
		case err := <-errCh:
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				return fmt.Errorf("error running server: %w", err)
			}
			return nil
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := server.Shutdown(shutdownCtx); err != nil {
				return fmt.Errorf("error shutting down server: %w", err)
			}
			if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
				return fmt.Errorf("error running server: %w", err)
			}
			return nil
		}
	},
}

func serveAddress(host, port string) string {
	return net.JoinHostPort(host, port)
}

func doServeRefresh(pack *core.Pack, index *core.Index) error {
	var err error
	*pack, err = core.LoadPack()
	if err != nil {
		return err
	}
	*index, err = pack.LoadIndex()
	if err != nil {
		return err
	}
	err = index.Refresh()
	if err != nil {
		return err
	}
	err = index.Write()
	if err != nil {
		return err
	}
	err = pack.UpdateIndexHash()
	if err != nil {
		return err
	}
	err = pack.Write()
	if err != nil {
		return err
	}
	fmt.Println("Index refreshed!")

	return nil
}

func init() {
	rootCmd.AddCommand(serveCmd)

	serveCmd.Flags().IntP("port", "p", 8080, "The port to run the server on")
	_ = viper.BindPFlag("serve.port", serveCmd.Flags().Lookup("port"))
	serveCmd.Flags().String("host", "127.0.0.1", "The interface address to bind the server to")
	_ = viper.BindPFlag("serve.host", serveCmd.Flags().Lookup("host"))
	serveCmd.Flags().BoolP("refresh", "r", true, "Automatically refresh the index file")
	_ = viper.BindPFlag("serve.refresh", serveCmd.Flags().Lookup("refresh"))
	serveCmd.Flags().Bool("basic", false, "Disable refreshing and allow all files in the directory, rather than just files listed in the index")
	_ = viper.BindPFlag("serve.basic", serveCmd.Flags().Lookup("basic"))
}

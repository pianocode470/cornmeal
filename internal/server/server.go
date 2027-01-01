// Package server holds the HTTP handlers and middleware.
package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/pianocode470/cornmeal/internal/auth"
	"github.com/pianocode470/cornmeal/internal/backup"
	"github.com/pianocode470/cornmeal/internal/grocery"
	"github.com/pianocode470/cornmeal/internal/importer"
	"github.com/pianocode470/cornmeal/internal/licenses"
	"github.com/pianocode470/cornmeal/internal/photos"
	"github.com/pianocode470/cornmeal/internal/plan"
	"github.com/pianocode470/cornmeal/internal/recipes"
	"github.com/pianocode470/cornmeal/internal/trash"
	"github.com/pianocode470/cornmeal/web"
)

// maxBodyBytes caps request bodies unless a handler sets its own limit.
const maxBodyBytes = 1 << 20

// Options configures the handler.
type Options struct {
	Version string
	Log     *slog.Logger
	// DB is checked by /healthz. It may be nil in tests.
	DB Pinger
	// Auth stores the household and signed-in devices.
	Auth *auth.Store
	// Limiter slows down password guessing.
	Limiter *auth.Limiter
	// RecipesFolder lets setup and Settings choose where recipes come from.
	// Only computer installs have one; it is nil in a container, where the
	// folder is the /recipes mount.
	RecipesFolder RecipesFolder
	// ShowOnScreen shows a message in a window on the computer the server
	// runs on and waits until it is closed. It is nil where there is no
	// screen, such as in a container.
	ShowOnScreen func(text string)
	// Container says the app runs from its container image.
	Container bool
	// HTTPS marks session cookies Secure even when TLS ends at a proxy.
	HTTPS bool
	// Backups lists the database backups. It may be nil in tests.
	Backups BackupLister
	// Recipes and Imports hold the household's recipes and recipe files.
	Recipes *recipes.Store
	Imports *importer.Store
	// Plan is the meal board; Checks holds grocery list ticks; Sent holds
	// lists on their way from a computer to a phone.
	Plan   *plan.Store
	Checks *grocery.Checks
	Sent   *grocery.Sent
	// Photos holds the recipes' photos.
	Photos *photos.Store
	// Trash holds deleted recipes until they are put back or gone for good.
	Trash *trash.Store
	// Uploads imports PDFs chosen in the app and scans the recipes
	// folder. It may be nil in tests.
	Uploads Uploader
	// Updates finds and installs new versions. It may be nil in tests.
	Updates Updates
}

// Uploader is the part of the folder watcher the import API needs.
type Uploader interface {
	Upload(ctx context.Context, household int64, name string, data []byte) (importer.UploadResult, error)
	// ImportNow scans the recipes folder right away, in the background.
	ImportNow(ctx context.Context, household int64) error
	Progress(household int64) importer.Progress
	// Original opens the app's copy of an imported PDF.
	Original(ctx context.Context, household, id int64) (*os.File, string, error)
}

// RecipesFolder is the recipes folder of a computer install.
type RecipesFolder interface {
	// Current is the folder in use.
	Current() string
	// Set checks, creates, saves and switches to dir. Its errors are
	// plain-language messages for the person setting up.
	Set(dir string) error
	// CanBrowse says whether Browse can show a folder window.
	CanBrowse() bool
	// Browse shows the computer's folder window and waits for a choice.
	Browse() (string, bool)
}

// BackupLister is the part of the backup manager the API needs.
type BackupLister interface {
	List() ([]backup.Backup, error)
}

// Pinger is the part of the database the health check needs.
type Pinger interface {
	PingContext(ctx context.Context) error
}

// New returns the app's root handler.
func New(opts Options) http.Handler {
	if opts.Log == nil {
		opts.Log = slog.New(slog.DiscardHandler)
	}
	if opts.Auth == nil || opts.Limiter == nil || opts.Recipes == nil || opts.Imports == nil || opts.Photos == nil || opts.Plan == nil || opts.Checks == nil || opts.Sent == nil || opts.Trash == nil {
		panic("server: Options.Auth, Limiter, Recipes, Imports, Photos, Plan, Checks, Sent and Trash are required")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if opts.DB != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := opts.DB.PingContext(ctx); err != nil {
				opts.Log.Error("health check: database", "err", err)
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "database unavailable"})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"version": opts.Version})
	})
	mux.HandleFunc("GET /api/licenses", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(licenses.JSON())
	})

	ah := &authHandlers{opts: opts, resetLimiter: auth.NewLimiter(5, 50, 15*time.Minute)}
	ah.register(mux)
	ah.registerRecipes(mux)
	ah.registerPhotos(mux)
	ah.registerTrash(mux)
	ah.registerPlan(mux)
	ah.registerGrocery(mux)
	ah.registerUpdate(mux)

	static, err := fs.Sub(web.Files, "static")
	if err != nil {
		panic(err) // the embedded folder is fixed at build time
	}
	mux.Handle("GET /", http.FileServerFS(static))

	var h http.Handler = mux
	h = limitBody(h)
	h = http.NewCrossOriginProtection().Handler(h)
	h = securityHeaders(h)
	h = logRequests(opts.Log, h)
	return h
}

// securityHeaders sets headers that apply to every response.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// limitBody caps every request body at 1 MB, except PDF uploads, which
// may be up to 50 MB, and photos.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(maxBodyBytes)
		if r.Method == http.MethodPost && r.URL.Path == "/api/imports" {
			limit = maxUploadBytes
		}
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/recipes/") && strings.HasSuffix(r.URL.Path, "/photo") {
			limit = photos.MaxUpload
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

// logRequests logs method, path and status. It never logs query strings,
// bodies or headers, which could hold secrets or recipe contents.
func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/healthz" {
			return
		}
		log.Info("request", "method", r.Method, "path", r.URL.Path, "status", sw.status, "ms", time.Since(start).Milliseconds())
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

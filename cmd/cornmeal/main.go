// Command cornmeal runs the Cornmeal server: the web app, the API, the
// recipes folder watcher and (in later phases) the import jobs.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // the scratch image has no time zone files; this lets TZ=America/Chicago work

	"github.com/pianocode470/cornmeal/internal/auth"
	"github.com/pianocode470/cornmeal/internal/backup"
	"github.com/pianocode470/cornmeal/internal/db"
	"github.com/pianocode470/cornmeal/internal/desktop"
	"github.com/pianocode470/cornmeal/internal/grocery"
	"github.com/pianocode470/cornmeal/internal/importer"
	"github.com/pianocode470/cornmeal/internal/photos"
	"github.com/pianocode470/cornmeal/internal/plan"
	"github.com/pianocode470/cornmeal/internal/recipes"
	"github.com/pianocode470/cornmeal/internal/server"
	"github.com/pianocode470/cornmeal/internal/trash"
	"github.com/pianocode470/cornmeal/internal/update"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// desktopBuild is set to "true" in the Windows, Mac and Linux downloads
// (tools/release). Then double-clicking the program, which runs it with no
// command, installs or opens Cornmeal instead of serving in the
// foreground. The container and "go run" keep serving.
var desktopBuild = ""

// updateSource is the GitHub repository ("owner/name") whose releases hold
// the downloads, and updateKey the public key they are signed with. Both are
// set at build time by tools/release. Without them the app doesn't look for
// updates.
var updateSource, updateKey string

func main() {
	desktop.AttachConsole()
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	cmd := "serve"
	if desktopBuild == "true" {
		cmd = "launch"
	}
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "serve":
		if len(args) > 1 && args[1] == "--desktop" {
			return serveDesktop(stderr)
		}
		return serve(stdout, nil)
	case "healthcheck":
		return healthcheck(stderr)
	case "version":
		fmt.Fprintln(stdout, version)
		return 0
	case "reset-password":
		return resetPassword(stdout, stderr)
	case "apply-update", "install-update":
		return updateCommand(cmd, stderr) // used by the app itself, see internal/desktop/update.go
	case "launch", "install", "uninstall", "open":
		return desktopCommand(cmd, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q (want serve, install, uninstall, open, reset-password, healthcheck or version)\n", cmd)
		return 2
	}
}

// desktopCommand installs, removes or opens Cornmeal on this computer.
func desktopCommand(cmd string, stdout, stderr io.Writer) int {
	in, err := desktop.New(version, stdout)
	if err != nil {
		fmt.Fprintln(stderr, err)
		desktop.ShowMessage("Cornmeal could not start: " + err.Error())
		return 1
	}
	switch cmd {
	case "launch":
		err = in.Launch()
	case "install":
		err = in.InstallAndShow()
	case "uninstall":
		err = in.Uninstall()
	case "open":
		err = in.Open()
	}
	if err != nil {
		in.Fail(err)
		return 1
	}
	return 0
}

// resetPassword prints a one-time code for choosing a new household password.
// Being able to run this program where the data is shows that the person has
// the computer or NAS itself, not just its network. The server, which may be
// running at the same time, reads the code from the database.
func resetPassword(stdout, stderr io.Writer) int {
	code, err := newResetCode(resetDataDir())
	text := "Cornmeal could not make a reset code: "
	if err != nil {
		text += err.Error()
		fmt.Fprintln(stderr, text)
	} else {
		text = server.ResetCodeMessage(code)
		fmt.Fprintln(stdout, text)
	}
	if desktopBuild == "true" {
		desktop.ShowMessage(text) // it may not have been run from a terminal
	}
	if err != nil {
		return 1
	}
	return 0
}

// resetDataDir is the data folder of the Cornmeal to reset: the installed
// one on a computer, otherwise the one "serve" would use.
func resetDataDir() string {
	if desktopBuild == "true" && server.Setting("CORNMEAL_DATA_DIR") == "" {
		if paths, err := desktop.DefaultPaths(); err == nil {
			if _, found, err := desktop.LoadSettings(paths.Home); err == nil && found {
				return paths.Data
			}
		}
	}
	return server.ConfigFromEnv().DataDir
}

func newResetCode(dataDir string) (string, error) {
	// Opening the database would create a new, empty one in a wrong folder.
	if _, err := os.Stat(db.File(dataDir)); err != nil {
		return "", fmt.Errorf("its database isn't in the folder %q. Run this where Cornmeal runs, with the same settings", dataDir)
	}
	database, err := db.Open(context.Background(), dataDir)
	if err != nil {
		return "", err
	}
	defer database.Close()
	code, err := auth.NewStore(database.DB).NewResetCode(context.Background())
	if errors.Is(err, auth.ErrNotSetUp) {
		return "", errors.New("it isn't set up yet, so there is no password to reset. Open the app to choose one")
	}
	return code, err
}

// updateCommand runs one half of an update. It has no window or terminal, so
// everything goes to logs/update.log.
func updateCommand(cmd string, stderr io.Writer) int {
	in, err := desktop.New(version, nil)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	logFile, err := desktop.OpenUpdateLog(in.Paths.Home)
	if err != nil {
		fmt.Fprintln(stderr, "cannot open the update log:", err)
		return 1
	}
	defer logFile.Close()
	in.Out = logFile
	if cmd == "apply-update" {
		err = in.ApplyUpdate()
	} else {
		err = in.InstallUpdate()
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// newUpdates sets up the update check. installed is set for a computer
// install, the only kind that can replace itself.
func newUpdates(cfg server.Config, installed *desktop.Paths, backups *backup.Manager, log *slog.Logger) *update.Manager {
	opts := update.Options{
		Current:   version,
		Source:    update.NewSource(updateSource, updateKey),
		Container: cfg.Container,
		Auto:      cfg.UpdateCheck,
		Log:       log,
		Backup: func(ctx context.Context) error {
			_, err := backups.Run(ctx)
			return err
		},
	}
	if installed != nil {
		if in, err := desktop.New(version, nil); err != nil {
			log.Warn("updates can't be installed from Settings", "err", err)
		} else if u := desktop.NewUpdater(in, cfg.DataDir); u != nil {
			opts.Installer = u // a nil *Updater must not become a non-nil Installer
		}
	}
	return update.NewManager(opts)
}

// serveDesktop runs the server installed by "cornmeal install": folders
// and port come from the install, and the log goes to a file
// because there is no terminal to print to.
func serveDesktop(stderr io.Writer) int {
	paths, err := desktop.DefaultPaths()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	settings, found, err := desktop.LoadSettings(paths.Home)
	if err != nil || !found {
		fmt.Fprintln(stderr, "Cornmeal is not installed; run \"cornmeal install\"", err)
		return 1
	}
	paths = paths.WithSettings(settings)
	for k, v := range paths.Env(settings) {
		if server.Setting(k) == "" {
			os.Setenv(k, v)
		}
	}
	logFile, err := desktop.OpenLog(paths.Home)
	if err != nil {
		fmt.Fprintln(stderr, "cannot open the log file:", err)
		return 1
	}
	defer logFile.Close()
	return serve(logFile, &paths)
}

// serve runs the server in the foreground. installed is set for a computer
// install, whose recipes folder can be chosen in the app.
func serve(stdout io.Writer, installed *desktop.Paths) int {
	log := slog.New(slog.NewJSONHandler(stdout, nil))
	cfg := server.ConfigFromEnv()

	database, err := db.Open(context.Background(), cfg.DataDir)
	if err != nil {
		log.Error("cannot open the database: check that the data folder exists and is writable by the container's user",
			"data_dir", cfg.DataDir, "uid", os.Getuid(), "gid", os.Getgid(), "err", err)
		return 1
	}
	defer database.Close()
	schema, _ := database.SchemaVersion(context.Background())
	log.Info("database ready", "data_dir", cfg.DataDir, "schema_version", schema)

	store := auth.NewStore(database.DB)
	setupNeeded, err := store.SetupNeeded(context.Background())
	if err != nil {
		log.Error("cannot read the database", "err", err)
		return 1
	}
	if setupNeeded {
		log.Warn("first-time setup: open the app now and choose the household password; until then, anyone who can reach it could")
	}

	backups := backup.New(database.DB, cfg.DataDir, log)
	imports := importer.NewStore(database.DB)
	recipeStore := recipes.NewStore(database.DB)
	if n, err := recipeStore.IndexMissing(context.Background()); err != nil {
		log.Error("could not prepare recipe search", "err", err)
	} else if n > 0 {
		log.Info("prepared older recipes for search", "recipes", n)
	}

	photoStore := photos.NewStore(database.DB, cfg.DataDir)
	trashStore := trash.NewStore(database.DB, cfg.DataDir, log)
	watcher := &importer.Watcher{
		Dir:       cfg.RecipesDir,
		DataDir:   cfg.DataDir,
		Store:     imports,
		Recipes:   recipeStore,
		Photos:    photoStore,
		Interval:  cfg.ScanInterval,
		Log:       log,
		Household: store.OnlyHousehold,
	}
	// A computer install lets setup and Settings choose the recipes folder.
	var recipesFolder server.RecipesFolder
	if installed != nil {
		p := *installed
		p.Recipes = cfg.RecipesDir // the folder actually watched
		recipesFolder = desktop.NewRecipesFolder(p, func(dir string) {
			watcher.SetDir(dir)
			log.Info("watching the recipes folder", "dir", dir, "every_seconds", int(cfg.ScanInterval.Seconds()))
		})
	}
	// On a Windows or Mac computer a forgotten password is reset with a code
	// shown on its own screen.
	var showOnScreen func(string)
	if installed != nil && desktop.CanShowMessage() {
		showOnScreen = desktop.ShowMessage
	}
	updates := newUpdates(cfg, installed, backups, log)

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: server.New(server.Options{
			Version:       version,
			Log:           log,
			DB:            database,
			Auth:          store,
			Limiter:       auth.NewLimiter(5, 50, 15*time.Minute),
			RecipesFolder: recipesFolder,
			ShowOnScreen:  showOnScreen,
			Container:     cfg.Container,
			HTTPS:         cfg.HTTPS,
			Backups:       backups,
			Recipes:       recipeStore,
			Photos:        photoStore,
			Trash:         trashStore,
			Imports:       imports,
			Plan:          plan.NewStore(database.DB),
			Checks:        grocery.NewChecks(database.DB),
			Sent:          grocery.NewSent(database.DB),
			Uploads:       watcher,
			Updates:       updates,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go backups.Schedule(ctx, cfg.BackupHour)

	// Before setup, a computer install has no recipes folder yet; choosing
	// one logs it.
	if installed == nil || !setupNeeded {
		log.Info("watching the recipes folder", "dir", cfg.RecipesDir, "every_seconds", int(cfg.ScanInterval.Seconds()))
	}
	go watcher.Run(ctx)
	go trashStore.Run(ctx)
	go updates.Run(ctx)

	errc := make(chan error, 1)
	go func() {
		log.Info("starting", "addr", cfg.Addr, "version", version)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		log.Error("server stopped", "err", err)
		return 1
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("shutdown", "err", err)
		return 1
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("server stopped", "err", err)
		return 1
	}
	return 0
}

// healthcheck asks the running server if it is healthy. The container image
// has no shell or curl, so its HEALTHCHECK runs this instead.
func healthcheck(stderr io.Writer) int {
	url := server.HealthURL(server.ConfigFromEnv().Addr)
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		fmt.Fprintln(stderr, "unhealthy:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(stderr, "unhealthy: status", resp.StatusCode)
		return 1
	}
	return 0
}

package server

import (
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds settings read from the environment.
type Config struct {
	// Addr is the address to listen on, such as ":8080".
	Addr string
	// DataDir holds the database, PDF copies and backups.
	DataDir string
	// RecipesDir is the folder people drop recipe files into.
	RecipesDir string
	// ScanInterval is how often RecipesDir is checked for new files.
	ScanInterval time.Duration
	// HTTPS says the app is reached over HTTPS (through a reverse proxy or
	// Tailscale), so session cookies can be marked Secure.
	HTTPS bool
	// BackupHour is the local hour (0-23) for the nightly backup.
	BackupHour int
	// UpdateCheck lets the app ask GitHub about once an hour whether a
	// new version is out.
	UpdateCheck bool
	// Container says the app runs from its container image, which can't be
	// replaced from inside.
	Container bool
}

// ConfigFromEnv reads the configuration from CORNMEAL_* environment variables.
func ConfigFromEnv() Config {
	return Config{
		Addr:         envOr("CORNMEAL_ADDR", ":8080"),
		DataDir:      envOr("CORNMEAL_DATA_DIR", "data"),
		RecipesDir:   envOr("CORNMEAL_RECIPES_DIR", "recipes"),
		ScanInterval: scanInterval(Setting("CORNMEAL_SCAN_SECONDS")),
		HTTPS:        Setting("CORNMEAL_HTTPS") == "true",
		BackupHour:   backupHour(Setting("CORNMEAL_BACKUP_HOUR")),
		UpdateCheck:  Setting("CORNMEAL_UPDATE_CHECK") != "false",
		Container:    Setting("CORNMEAL_CONTAINER") == "true", // set in the Dockerfile
	}
}

// backupHour parses CORNMEAL_BACKUP_HOUR, falling back to 3 AM.
func backupHour(s string) int {
	h, err := strconv.Atoi(s)
	if err != nil || h < 0 || h > 23 {
		return 3
	}
	return h
}

// scanInterval parses CORNMEAL_SCAN_SECONDS (5 to 3600), falling back to
// 30 seconds. A floor keeps a typo from hammering the NAS's disks.
func scanInterval(s string) time.Duration {
	n, err := strconv.Atoi(s)
	if err != nil || n < 5 || n > 3600 {
		return 30 * time.Second
	}
	return time.Duration(n) * time.Second
}

// HealthURL returns the local health check address for a listen address.
func HealthURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		host, port = "", "8080"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz"
}

func envOr(key, fallback string) string {
	if v := Setting(key); v != "" {
		return v
	}
	return fallback
}

// Setting reads a CORNMEAL_* environment variable. The app used to be
// called Foods Day, so containers set up back then still pass FOODSDAY_*
// names; those keep working when the new name isn't set.
func Setting(name string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return os.Getenv(strings.Replace(name, "CORNMEAL_", "FOODSDAY_", 1))
}

package server

import "testing"

// Containers set up when the app was called Foods Day pass FOODSDAY_* names.
func TestOldSettingNamesStillWork(t *testing.T) {
	t.Setenv("FOODSDAY_DATA_DIR", "/old")
	t.Setenv("FOODSDAY_HTTPS", "true")
	t.Setenv("FOODSDAY_BACKUP_HOUR", "5")
	t.Setenv("CORNMEAL_BACKUP_HOUR", "7")
	cfg := ConfigFromEnv()
	if cfg.DataDir != "/old" || !cfg.HTTPS {
		t.Errorf("old names ignored: %+v", cfg)
	}
	if cfg.BackupHour != 7 {
		t.Errorf("backup hour %d, want the new name to win", cfg.BackupHour)
	}
}

package backup_test

import (
	"compress/gzip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"wakebox/relay/internal/auth"
	"wakebox/relay/internal/store"
)

// TestBackup_ProducesRestorableFile exercises deploy/backup.sh against a
// throwaway SQLite DB: insert a sentinel row, run the script with the rclone
// step disabled (WAKEBOX_BACKUP_REMOTE empty), then open the resulting .bak.gz
// and confirm the sentinel survives the round-trip.
//
// Skipped on hosts missing bash / sqlite3 / gzip — Phase F (CI) will install
// these in the runner.
func TestBackup_ProducesRestorableFile(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping backup integration test in -short mode")
	}
	for _, bin := range []string{"bash", "sqlite3", "gzip"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not on PATH: %v", bin, err)
		}
	}

	script := scriptPath(t)

	srcDir := t.TempDir()
	srcDB := filepath.Join(srcDir, "src.db")

	const sentinelID = "WB-BACKUP01"
	const sentinelToken = "backup-test-token"
	func() {
		s, err := store.New(srcDB)
		if err != nil {
			t.Fatalf("store.New(src): %v", err)
		}
		defer s.Close()
		if err := s.InsertDevice(store.Device{
			ID:              sentinelID,
			DeviceTokenHash: auth.HashToken(sentinelToken),
			CreatedAt:       time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatalf("InsertDevice: %v", err)
		}
	}()

	backupDir := t.TempDir()
	cmd := exec.Command("bash", script)
	cmd.Env = append(os.Environ(),
		"WAKEBOX_DB="+srcDB,
		"WAKEBOX_BACKUP_DIR="+backupDir,
		"WAKEBOX_BACKUP_REMOTE=",            // skip rclone
		"WAKEBOX_BACKUP_RETENTION_DAYS=999", // don't prune the fresh backup
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("backup.sh failed: %v\noutput:\n%s", err, out)
	}

	matches, err := filepath.Glob(filepath.Join(backupDir, "wakebox-*.db.bak.gz"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("expected exactly one .bak.gz file in %s, got %d: %v", backupDir, len(matches), matches)
	}

	restoredDB := filepath.Join(srcDir, "restored.db")
	if err := gunzipTo(matches[0], restoredDB); err != nil {
		t.Fatalf("gunzip: %v", err)
	}

	restored, err := store.New(restoredDB)
	if err != nil {
		t.Fatalf("store.New(restored): %v", err)
	}
	defer restored.Close()

	got, err := restored.GetDeviceByID(sentinelID)
	if err != nil {
		t.Fatalf("GetDeviceByID after restore: %v", err)
	}
	if got.ID != sentinelID || got.DeviceTokenHash != auth.HashToken(sentinelToken) {
		t.Errorf("restored device = %+v, want id=%s, matching token hash", got, sentinelID)
	}
}

// scriptPath resolves deploy/backup.sh from the test file's location, so the
// test works regardless of the directory `go test` is invoked from.
func scriptPath(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("runtime.Caller failed")
	}
	return filepath.Join(filepath.Dir(thisFile), "..", "..", "..", "deploy", "backup.sh")
}

func gunzipTo(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	gz, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	defer gz.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, gz)
	return err
}

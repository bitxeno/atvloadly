package manager

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
)

// ActivityLogEntry describes one completed install or refresh run. Log files
// are immutable and keyed by RunID; task_<app id>.log remains the latest-log
// compatibility path used by the rest of the application.
type ActivityLogEntry struct {
	RunID      string    `json:"run_id"`
	AppID      uint      `json:"app_id"`
	AppName    string    `json:"app_name"`
	CustomName string    `json:"custom_name,omitempty"`
	Device     string    `json:"device"`
	Version    string    `json:"version,omitempty"`
	FinishedAt time.Time `json:"finished_at"`
	Status     string    `json:"status"`
}

// maxActivityRunsPerApp bounds the saved runs of one app. A device that stays
// off adds a failed run for every scheduled try (8 a night by default), and a
// debug-mode log is about 2 MB.
const maxActivityRunsPerApp = 50

var activityHistoryMu sync.Mutex
var activityHistoryCacheDir string
var activityHistoryCache []ActivityLogEntry
var activityHistoryCacheLoaded bool

func activityHistoryDir() string {
	return filepath.Join(app.Config.Server.DataDir, "log", "history")
}

func saveActivityLog(appID uint, details ActivityLogEntry, data string) error {
	activityHistoryMu.Lock()
	defer activityHistoryMu.Unlock()

	historyDir, err := openActivityHistoryUnlocked()
	if err != nil {
		return err
	}
	// This run overwrites task_<id>.log next: keep the old one first.
	if err := preserveLegacyLogUnlocked(historyDir, appID, details); err != nil {
		return err
	}

	entry, err := writeActivityLog(historyDir, appID, time.Now().UTC(), details, data)
	if err != nil {
		return err
	}
	activityHistoryCache = append(activityHistoryCache, entry)
	sortActivityHistoryUnlocked()
	pruneActivityHistoryUnlocked(historyDir, appID)
	return nil
}

// pruneActivityHistoryUnlocked deletes the runs of appID past the newest
// maxActivityRunsPerApp. The cache is sorted newest first.
func pruneActivityHistoryUnlocked(historyDir string, appID uint) {
	kept, seen := activityHistoryCache[:0], 0
	for _, entry := range activityHistoryCache {
		if entry.AppID == appID {
			seen++
			if seen > maxActivityRunsPerApp {
				// Metadata first: a run is listed only while its metadata exists.
				_ = os.Remove(filepath.Join(historyDir, entry.RunID+".json"))
				_ = os.Remove(filepath.Join(historyDir, entry.RunID+".log"))
				continue
			}
		}
		kept = append(kept, entry)
	}
	activityHistoryCache = kept
}

// PreserveLegacyActivityLogs copies the pre-history task_<id>.log of each app
// without history into the history, so the Activity list shows it as a normal
// run before the app runs again. details maps app IDs to their row labels.
func PreserveLegacyActivityLogs(details map[uint]ActivityLogEntry) error {
	activityHistoryMu.Lock()
	defer activityHistoryMu.Unlock()

	historyDir, err := openActivityHistoryUnlocked()
	if err != nil {
		return err
	}
	for appID, d := range details {
		if err := preserveLegacyLogUnlocked(historyDir, appID, d); err != nil {
			return err
		}
	}
	sortActivityHistoryUnlocked()
	return nil
}

func openActivityHistoryUnlocked() (string, error) {
	historyDir := activityHistoryDir()
	if err := os.MkdirAll(historyDir, 0o700); err != nil {
		return "", err
	}
	// Tighten a folder made by an earlier build. Some file systems (FAT,
	// exFAT, network shares) refuse chmod; the history still works there.
	_ = os.Chmod(historyDir, 0o700)
	return historyDir, loadActivityHistoryUnlocked(historyDir)
}

// preserveLegacyLogUnlocked copies the last pre-history log of an app that has
// no history yet. Earlier attempts were already overwritten and cannot be
// reconstructed.
func preserveLegacyLogUnlocked(historyDir string, appID uint, details ActivityLogEntry) error {
	if appID == 0 {
		return nil
	}
	for _, entry := range activityHistoryCache {
		if entry.AppID == appID {
			return nil
		}
	}
	legacyPath := filepath.Join(filepath.Dir(historyDir), fmt.Sprintf("task_%d.log", appID))
	legacyData, err := os.ReadFile(legacyPath)
	if err != nil || len(legacyData) == 0 {
		return nil
	}
	info, err := os.Stat(legacyPath)
	if err != nil {
		return err
	}
	// A saved task log holds the engine output, whose success marker
	// installSucceeded knows; no marker tells a failure apart.
	details.Status = "unknown"
	if installSucceeded(string(legacyData)) {
		details.Status = "success"
	}
	entry, err := writeActivityLog(historyDir, appID, info.ModTime().UTC(), details, string(legacyData))
	if err != nil {
		return err
	}
	activityHistoryCache = append(activityHistoryCache, entry)
	return nil
}

func sortActivityHistoryUnlocked() {
	sort.Slice(activityHistoryCache, func(i, j int) bool {
		return activityHistoryCache[i].FinishedAt.After(activityHistoryCache[j].FinishedAt)
	})
}

func writeActivityLog(historyDir string, appID uint, finishedAt time.Time, entry ActivityLogEntry, data string) (ActivityLogEntry, error) {
	runID, err := newActivityLogID()
	if err != nil {
		return ActivityLogEntry{}, err
	}
	entry.RunID = runID
	entry.AppID = appID
	entry.FinishedAt = finishedAt
	logPath := filepath.Join(historyDir, runID+".log")
	if err := os.WriteFile(logPath, []byte(data), 0o600); err != nil {
		return ActivityLogEntry{}, err
	}
	metadata, err := json.Marshal(entry)
	if err != nil {
		_ = os.Remove(logPath)
		return ActivityLogEntry{}, err
	}
	metadataPath := filepath.Join(historyDir, runID+".json")
	tempPath := metadataPath + ".tmp"
	if err := os.WriteFile(tempPath, metadata, 0o600); err != nil {
		_ = os.Remove(logPath)
		return ActivityLogEntry{}, err
	}
	if err := os.Rename(tempPath, metadataPath); err != nil {
		_ = os.Remove(tempPath)
		_ = os.Remove(logPath)
		return ActivityLogEntry{}, err
	}
	return entry, nil
}

// ActivityDeviceLabel names the device of a run: the known device's name, or
// fallback when it is unknown. An app record's Device holds the MAC address
// for apps added on the install page.
func ActivityDeviceLabel(udid, fallback string) string {
	if dev, found := GetDeviceByUDID(udid); found && dev != nil && dev.Name != "" {
		return dev.Name
	}
	return fallback
}

func ListActivityLogs() ([]ActivityLogEntry, error) {
	activityHistoryMu.Lock()
	defer activityHistoryMu.Unlock()
	if err := loadActivityHistoryUnlocked(activityHistoryDir()); err != nil {
		return nil, err
	}
	return append([]ActivityLogEntry(nil), activityHistoryCache...), nil
}

func loadActivityHistoryUnlocked(historyDir string) error {
	if activityHistoryCacheDir == historyDir && activityHistoryCacheLoaded {
		return nil
	}
	activityHistoryCacheDir = historyDir
	activityHistoryCache = nil
	activityHistoryCacheLoaded = false
	entries, err := os.ReadDir(historyDir)
	if errors.Is(err, os.ErrNotExist) {
		activityHistoryCacheLoaded = true
		return nil
	}
	if err != nil {
		return err
	}
	activityHistoryCache = make([]ActivityLogEntry, 0, len(entries)/2)
	for _, file := range entries {
		if file.IsDir() || !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(historyDir, file.Name()))
		if err != nil {
			continue
		}
		var entry ActivityLogEntry
		if json.Unmarshal(data, &entry) != nil || !validActivityLogID(entry.RunID) {
			continue
		}
		if _, err := os.Stat(filepath.Join(historyDir, entry.RunID+".log")); err != nil {
			continue
		}
		activityHistoryCache = append(activityHistoryCache, entry)
	}
	sortActivityHistoryUnlocked()
	activityHistoryCacheLoaded = true
	return nil
}

func ReadActivityLog(runID string) (string, error) {
	if !validActivityLogID(runID) {
		return "", os.ErrNotExist
	}
	data, err := os.ReadFile(filepath.Join(activityHistoryDir(), runID+".log"))
	return string(data), err
}

func validActivityLogID(runID string) bool {
	if len(runID) != 32 {
		return false
	}
	_, err := hex.DecodeString(runID)
	return err == nil
}

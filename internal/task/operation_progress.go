package task

import (
	"context"
	"fmt"
	"strings"

	"github.com/bitxeno/atvloadly/internal/manager"
)

// Operation names of the app data operations the progress describes.
const (
	OperationBackup  = "backup"
	OperationRestore = "restore"
)

// States of an app operation.
const (
	OperationStateQueued  = "queued"
	OperationStateRunning = "running"
	OperationStateSuccess = "success"
	OperationStateError   = "error"
	// OperationStateCanceled is the state of an operation the user interrupted
	// while it was cancelable.
	OperationStateCanceled = "canceled"
)

// Steps of an app operation. The frontend maps these keys to labels.
const (
	OperationStepQueued  = "queued"
	OperationStepPrepare = "prepare"
	OperationStepScan    = "scan"
	OperationStepBackup  = "backup"
	OperationStepPack    = "pack"
	OperationStepRestore = "restore"
	OperationStepDone    = "done"
)

// OperationProgress is the live progress of one backup or restore
// operation, polled by the app operation dialog. Percent is 0-100 for the
// current step, or -1 while unknown; Detail carries the counters of the
// current step (e.g. "123/456 · 12.3 MB / 45.6 MB").
type OperationProgress struct {
	Operation string `json:"operation"`
	State     string `json:"state"`
	Step      string `json:"step"`
	Percent   int    `json:"percent"`
	Detail    string `json:"detail,omitempty"`
	Error     string `json:"error,omitempty"`
	// Cancelable reports whether the running operation may still be
	// interrupted: the backup queue, prepare, backup and pack steps are, a
	// restore is not.
	Cancelable bool `json:"cancelable,omitempty"`
}

// setOperationProgress stores the current progress of the app's operation.
func (t *Task) setOperationProgress(appID uint, p OperationProgress) {
	t.operationProgress.Store(appID, p)
}

func (t *Task) operationProgressOf(appID uint) (OperationProgress, bool) {
	v, ok := t.operationProgress.Load(appID)
	if !ok {
		return OperationProgress{}, false
	}
	return v.(OperationProgress), true
}

// failOperationProgress marks the app's current operation as failed, keeping
// the step it stopped at.
func (t *Task) failOperationProgress(appID uint, err error) {
	p, _ := t.operationProgressOf(appID)
	p.State = OperationStateError
	p.Error = err.Error()
	p.Percent = -1
	p.Cancelable = false
	t.setOperationProgress(appID, p)
}

// GetOperationProgress returns the last known progress of the app's backup or
// restore operation. ok is false when the app has no such operation.
func GetOperationProgress(appID uint) (OperationProgress, bool) {
	return instance.operationProgressOf(appID)
}

// backupStepCancelable reports whether a backup step may be interrupted. The
// app on the device is never changed by a backup, so every backup step is
// cancelable; a restore never is.
func backupStepCancelable(step string) bool {
	return step == OperationStepQueued || step == OperationStepPrepare || step == OperationStepScan ||
		step == OperationStepBackup || step == OperationStepPack
}

// CancelOperation interrupts the app's dequeued or running backup operation
// when it is still cancelable and reports whether the cancel was accepted. A
// queued operation is marked canceled so the worker skips it; a running
// backup is stopped by canceling its context.
func CancelOperation(appID uint) bool {
	return instance.cancelOperation(appID)
}

func (t *Task) cancelOperation(appID uint) bool {
	p, ok := t.operationProgressOf(appID)
	if !ok || !p.Cancelable {
		return false
	}
	if p.State == OperationStateQueued {
		p.State = OperationStateCanceled
		p.Cancelable = false
		t.setOperationProgress(appID, p)
		return true
	}
	if p.State != OperationStateRunning {
		return false
	}
	v, ok := t.operationCancels.Load(appID)
	if !ok {
		return false
	}
	cancel, ok := v.(context.CancelFunc)
	if !ok {
		return false
	}
	cancel()
	return true
}

// markOperationCanceled records that the app's operation was interrupted:
// it keeps the step it stopped at, clears the progress percentage and is no
// longer cancelable.
func (t *Task) markOperationCanceled(appID uint) {
	p, _ := t.operationProgressOf(appID)
	p.State = OperationStateCanceled
	p.Cancelable = false
	p.Percent = -1
	p.Error = ""
	t.setOperationProgress(appID, p)
}

// backupProgressStep returns the step a backup engine event belongs to. A
// backup scans the container before copying it, which is its own step in the
// dialog: scanning only reads metadata, so it can take minutes on a container
// of many small files. A restore has no such step, because it counts the
// unpacked local tree instead.
func backupProgressStep(p manager.AppProgress) string {
	if p.Stage == "scan" {
		return OperationStepScan
	}
	return OperationStepBackup
}

// appProgressDetail formats the counters of a plumesign progress event for
// the dialog, e.g. "123/456 · 12.3 MB / 45.6 MB".
func appProgressDetail(p manager.AppProgress) string {
	switch p.Stage {
	case "scan":
		// The pre-walk reports the counters it has counted so far and only
		// knows the totals once it finishes.
		if p.TotalFiles > 0 {
			return fmt.Sprintf("%d · %s", p.TotalFiles, formatByteCount(p.TotalBytes))
		}
		if p.DoneFiles > 0 {
			detail := fmt.Sprintf("%d · %s", p.DoneFiles, formatByteCount(p.DoneBytes))
			if dir := shortScanPath(p.Path); dir != "" {
				detail += " · " + dir
			}
			return detail
		}
		return ""
	case "clean":
		return fmt.Sprintf("%d", p.DoneFiles)
	case "copy", "done":
		return fmt.Sprintf("%d/%d · %s / %s", p.DoneFiles, p.TotalFiles, formatByteCount(p.DoneBytes), formatByteCount(p.TotalBytes))
	default:
		return ""
	}
}

// Bounds of the path the scan step shows. The dialog is narrow and a container
// path can be a hundred characters of cache directory names, so the path is cut
// both by segment count and by length: it must stay on one line.
const (
	maxScanPathSegments = 3
	maxScanPathLength   = 40
)

// shortScanPath shortens a container-relative path to its first segments plus
// an ellipsis, e.g. "Library/Caches/WebKit/…". The entry's own name is dropped
// first, so a deep cache directory still names the folders the user knows. A
// single long segment is cut by length so the result always fits one line.
func shortScanPath(path string) string {
	if path == "" {
		return ""
	}
	segments := strings.Split(path, "/")
	if len(segments) > maxScanPathSegments {
		path = strings.Join(segments[:maxScanPathSegments], "/") + "/…"
	}
	return truncateRunes(path, maxScanPathLength)
}

// truncateRunes cuts s to at most max runes, ending with an ellipsis when
// something was removed. It counts runes, not bytes, so a path of non-ASCII
// names is not cut mid-character.
func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-1]) + "…"
}

func formatByteCount(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	default:
		return fmt.Sprintf("%.1f GB", float64(n)/(1024*1024*1024))
	}
}

package manager

import "sync"

// activeInstallLogs exposes the current output for installed-app refreshes so
// the Activity page can follow them while the task is running. Completed logs
// remain available through the per-app log files.
var activeInstallLogs sync.Map

func RegisterActiveInstallLog(id uint, install *InstallManager) {
	if id == 0 || install == nil {
		return
	}
	activeInstallLogs.Store(id, install)
}

func RemoveActiveInstallLog(id uint, install *InstallManager) {
	if id == 0 || install == nil {
		return
	}
	if current, ok := activeInstallLogs.Load(id); ok && current == install {
		activeInstallLogs.Delete(id)
	}
}

func ActiveInstallLog(id uint) (string, bool) {
	value, ok := activeInstallLogs.Load(id)
	if !ok {
		return "", false
	}
	install, ok := value.(*InstallManager)
	if !ok {
		return "", false
	}
	return install.OutputLog(), true
}

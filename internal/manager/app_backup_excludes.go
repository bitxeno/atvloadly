package manager

// defaultBackupExcludes are container-relative glob patterns passed to
// `plumesign app backup --exclude` for every app backup. They filter what is
// not app data: disk caches of common image loading libraries, caches that
// system frameworks and WebKit rebuild, launch screen snapshots, and the cache
// of a bundled web app.
//
// The patterns name cache directories only and never match app data:
// Preferences, Cookies, HTTPStorages or the app's own database files. tvOS apps
// may keep their only database in Library/Caches (e.g. Solfin's SQLiteData.db),
// so the whole Caches directory must not be excluded with --exclude-caches.
var defaultBackupExcludes = []string{
	// Image loading library disk caches.
	"Library/Caches/**/com.onevcat.Kingfisher.ImageCache.*", // Kingfisher
	"Library/Caches/**/com.hackemist.SDWebImageCache.*",     // SDWebImage
	"Library/Caches/**/com.github.kean.Nuke.*",              // Nuke

	// System / framework caches.
	"Library/Caches/**/com.apple.metal*", // Metal shader caches (metal, metalfe)
	"Library/Caches/**/com.apple.gpuarchiver",
	"Library/Caches/**/fsCachedData", // CFNetwork file-system cache
	"Library/Caches/**/Cache.db*",    // CFNetwork URL cache
	"Library/Caches/**/com.apple.dyld",
	"Library/Caches/**/Logs",
	"Library/Caches/WebKit", // WebKit network cache (http cache, disposable)

	// Launch screen snapshots kept by the system.
	"Library/SplashBoard",

	// WebKit's own data store beside the caches, and the cache of a web app
	// bundled in the container: both are rebuilt from the network.
	"Library/WebKit",
	"Documents/WebApplet",
}

// backupExcludeArgs returns the repeated --exclude flags of one backup.
func backupExcludeArgs() []string {
	args := make([]string, 0, len(defaultBackupExcludes)*2)
	for _, pattern := range defaultBackupExcludes {
		args = append(args, "--exclude", pattern)
	}
	return args
}

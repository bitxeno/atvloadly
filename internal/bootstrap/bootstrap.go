// Package bootstrap starts the atvloadly service: the initialization sequence
// of the server command, without the command line. The server command and the
// desktop app both run it, and the desktop app serves the web app on the
// listener it returns.
package bootstrap

import (
	"os"
	"path/filepath"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/bitxeno/atvloadly/internal/manager"
	"github.com/bitxeno/atvloadly/internal/secret"
	"github.com/bitxeno/atvloadly/internal/service"
	"github.com/bitxeno/atvloadly/internal/signing"
	"github.com/bitxeno/atvloadly/internal/task"
	"github.com/bitxeno/atvloadly/web"
)

// stopTimeout limits how long stop waits for a running install. Docker kills
// the container 10 seconds after asking it to stop.
const stopTimeout = 8 * time.Second

// Options configures a service run. Zero fields fall back to the same
// defaults the server command uses.
type Options struct {
	// ConfigFile is the yaml file to load; empty means the default location.
	ConfigFile string
	// Debug turns on debug logging and sql logging.
	Debug bool
	// Trace turns on trace logging and sql logging; implies Debug.
	Trace bool
	// Port overrides conf.Server.Port; zero keeps the configured port.
	// Port -1 binds a random free port instead.
	Port int
	// ListenAddr overrides conf.Server.ListenAddr.
	ListenAddr string
	// Zeroconf overrides conf.Zeroconf (mDNS device discovery) when set; nil
	// keeps the value from the config file or ZEROCONF_ENABLED.
	Zeroconf *bool
	// DataDir overrides conf.Server.DataDir, the directory holding the
	// database, settings, keys and logs; empty keeps the configured dir.
	DataDir string
}

// Run initializes the service and serves the web app. It returns after the
// listener is bound (the service keeps running in the background); stop shuts
// the web app down, gives a running install up to stopTimeout to finish and
// returns.
func Run(opts Options) (addr string, stop func(), err error) {
	conf, err := app.InitConfig(opts.ConfigFile, opts.Debug)
	if err != nil {
		return "", nil, err
	}
	if opts.DataDir != "" {
		conf.Server.DataDir = opts.DataDir
	}
	if _, err := app.ConfigureProcessTempDir(); err != nil {
		return "", nil, err
	}
	// The command-line flag has the highest precedence over the config file
	// and ZEROCONF_ENABLED, both of which InitConfig already applied.
	if opts.Zeroconf != nil {
		conf.Zeroconf = *opts.Zeroconf
	}
	settings, err := app.InitSettings(conf, opts.Debug)
	if err != nil {
		return "", nil, err
	}

	if opts.Trace {
		conf.Log.Level = "trace"
		conf.Db.Debug = true
	} else if opts.Debug {
		conf.Log.Level = "debug"
		conf.Db.Debug = true
	}
	if err := app.InitLogger(conf); err != nil {
		return "", nil, err
	}

	app.InitLanguage(settings.App.Language)

	if err := app.InitDb(conf); err != nil {
		return "", nil, err
	}
	initSigning(conf)
	initSecrets(conf)
	// Staged uploads and downloads abandoned by the install page; the task
	// scheduler repeats this every hour.
	if _, err := service.RemoveStaleTempFiles(); err != nil {
		log.Err(err).Msg("Failed to remove stale staged files")
	}

	// start jobs
	_ = task.ScheduleRefreshApps()
	manager.StartDeviceManager()
	// Release checks run independently of the app update interval; the
	// scheduler repeats them every 6 hours.
	go task.CheckRelease()

	port := conf.Server.Port
	if opts.Port > 0 {
		port = opts.Port
	}
	listenAddr := conf.Server.ListenAddr
	if opts.ListenAddr != "" {
		listenAddr = opts.ListenAddr
	}
	network, address := listenTarget(listenAddr, port)
	if opts.Port < 0 {
		// A random free port on loopback: the desktop app is not a network
		// service and must not collide with anything already listening.
		network, address = "tcp", "127.0.0.1:0"
	}
	listener, err := listen(network, address)
	if err != nil {
		return "", nil, err
	}
	serving := make(chan struct{})
	go func() {
		defer close(serving)
		if err := web.RunListener(listener); err != nil {
			log.Error(err.Error())
		}
	}()

	stop = func() {
		_ = listener.Close()
		<-serving
		task.Shutdown(stopTimeout)
		manager.StopDeviceManager()
	}
	return listener.Addr().String(), stop, nil
}

// initSigning configures the external certificate signing mode and removes
// the signing workspaces left behind by a previous crash. Failures are logged
// and do not prevent the server from starting.
func initSigning(conf *app.Configuration) {
	signing.Configure(conf.Signing.KeyFile, app.SigningWorkspaceRoot())
	removed, err := signing.RecoverWorkspaces()
	if err != nil {
		log.Err(err).Msg("Failed to recover signing workspaces")
	} else if removed > 0 {
		log.Infof("Removed %d stale signing workspace(s)", removed)
	}
	removeLegacySigningWorkspaces(conf)
	if removed, err := manager.RecoverAppleIDTempDirs(); err != nil {
		log.Err(err).Msg("Failed to recover Apple ID signing temp directories")
	} else if removed > 0 {
		log.Infof("Removed %d stale Apple ID signing temp directory(s)", removed)
	}
}

// removeLegacySigningWorkspaces removes the old <work_dir>/signing-work root.
// Startup happens before this process creates any workspace, so anything left
// there belongs to an earlier run or an earlier atvloadly version.
func removeLegacySigningWorkspaces(conf *app.Configuration) {
	root := filepath.Join(conf.Server.DataDir, "signing-work")
	if _, err := os.Lstat(root); err != nil {
		if !os.IsNotExist(err) {
			log.Warnf("Could not inspect legacy signing workspace root %s: %v", root, err)
		}
		return
	}
	if err := os.RemoveAll(root); err != nil {
		log.Warnf("Could not remove legacy signing workspace root %s: %v", root, err)
	}
}

// initSecrets configures the dedicated secret store. A stored GitHub token
// that cannot be opened only disables authenticated GitHub calls.
func initSecrets(conf *app.Configuration) {
	secret.Configure(conf.Secret.KeyFile)
	if err := app.CheckGitHubToken(); err != nil {
		log.Warnf("Stored GitHub token cannot be unlocked: %v", err)
	}
}

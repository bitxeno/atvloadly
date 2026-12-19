package server

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/bootstrap"
	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/fatih/color"
	"github.com/urfave/cli/v2"
)

var (
	flags = []cli.Flag{
		&cli.IntFlag{
			Name:    "port",
			Aliases: []string{"p"},
			Usage:   "Define an alternate web server port",
		},
		&cli.StringFlag{
			Name:    "listen-addr",
			EnvVars: []string{"LISTEN_ADDR"},
			Usage:   "Define an alternate web server listen address",
		},
		&cli.StringFlag{
			Name:    "config",
			Aliases: []string{"c"},
			Usage:   "Load configuration from `FILE`",
		},
		&cli.BoolFlag{
			Name:  "zeroconf",
			Usage: "Enable mDNS device discovery (Avahi on Linux); overrides the config file and ZEROCONF_ENABLED",
			// Value mirrors the config default so --help is not misleading;
			// IsSet in action() still distinguishes "not passed" (keep the
			// config/env value) from an explicit --zeroconf=false.
			Value: true,
		},
		&cli.BoolFlag{
			Name:    "debug",
			Aliases: []string{"vv"},
			Usage:   "Enable debug output",
			Value:   false,
		},
		&cli.BoolFlag{
			Name:    "verbose",
			Aliases: []string{"vvv"},
			Usage:   "Enable verbose output",
			Value:   false,
		},
	}

	Command = &cli.Command{
		Name:   "server",
		Usage:  "Run web server",
		Flags:  flags,
		Action: action,
	}
)

func action(c *cli.Context) error {
	printVersion()
	var zeroconf *bool
	if c.IsSet("zeroconf") {
		v := c.Bool("zeroconf")
		zeroconf = &v
	}
	_, stop, err := bootstrap.Run(bootstrap.Options{
		ConfigFile: c.String("config"),
		Debug:      c.Bool("debug"),
		Trace:      c.Bool("verbose"),
		Port:       c.Int("port"),
		ListenAddr: c.String("listen-addr"),
		Zeroconf:   zeroconf,
	})
	if err != nil {
		return err
	}
	defer stop()

	// Serve until docker stop (SIGTERM) or Ctrl+C, then let the deferred
	// stop() shut things down.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	log.Infof("Received %s, shutting down", <-signals)
	return nil
}

func printVersion() {
	_, _ = color.New(color.FgGreen).Print("Starting server version: ")
	_, _ = color.New(color.FgCyan).Printf("%s@%s@%v\n", app.Version.Version, app.Version.BuildDate, app.Mode)
}

package app

import (
	"os"
	"path/filepath"
	"strconv"

	"github.com/bitxeno/atvloadly/internal/cfg"
	"github.com/bitxeno/atvloadly/internal/db"
	"github.com/bitxeno/atvloadly/internal/i18n"
	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/bitxeno/atvloadly/internal/model"
	"github.com/creasty/defaults"
)

// load config from file
func InitConfig(path string, debug bool) (*Configuration, error) {
	var configuration Configuration
	if err := defaults.Set(&configuration); err != nil {
		return nil, err
	}
	if path == "" {
		path = filepath.Join(cfg.AppDataDir(), "config.yaml")
	}
	c, err := cfg.Load(path)
	if err != nil {
		return nil, err
	}
	if err := c.BindStruct(&configuration); err != nil {
		return nil, err
	}
	if configuration.Server.DataDir == "" {
		configuration.Server.DataDir = cfg.AppDataDir()
	}
	if configuration.Signing.KeyFile == "" {
		configuration.Signing.KeyFile = filepath.Join(configuration.Server.DataDir, "keys", "signing-identity.key")
	}
	if configuration.Secret.KeyFile == "" {
		configuration.Secret.KeyFile = filepath.Join(configuration.Server.DataDir, "keys", "secret-store.key")
	}
	// ZEROCONF_ENABLED overrides the config file so containers can toggle
	// device discovery without editing config.yaml. An invalid value is
	// ignored, keeping the configured/default value.
	if v := os.Getenv("ZEROCONF_ENABLED"); v != "" {
		if enabled, err := strconv.ParseBool(v); err == nil {
			configuration.Zeroconf = enabled
		} else {
			log.Warnf("Ignoring invalid ZEROCONF_ENABLED=%q, want true or false", v)
		}
	}
	// Same for MCP_ENABLED, MCP_TOKEN and CHECK_ORIGIN.
	if v := os.Getenv("MCP_ENABLED"); v != "" {
		if enabled, err := strconv.ParseBool(v); err == nil {
			configuration.MCP.Enabled = enabled
		} else {
			log.Warnf("Ignoring invalid MCP_ENABLED=%q, want true or false", v)
		}
	}
	if v := os.Getenv("MCP_TOKEN"); v != "" {
		configuration.MCP.Token = v
	}
	if v := os.Getenv("CHECK_ORIGIN"); v != "" {
		if enabled, err := strconv.ParseBool(v); err == nil {
			configuration.Server.CheckOrigin = enabled
		} else {
			log.Warnf("Ignoring invalid CHECK_ORIGIN=%q, want true or false", v)
		}
	}
	Config = &configuration

	if debug {
		c.PrintConfig()
	}

	return &configuration, nil
}

// load settings from file
func InitSettings(conf *Configuration, debug bool) (*SettingsConfiguration, error) {
	var settings SettingsConfiguration
	if err := defaults.Set(&settings); err != nil {
		return nil, err
	}

	confDir := conf.Server.DataDir
	if confDir == "" {
		confDir = cfg.AppDataDir()
	}
	path := filepath.Join(confDir, "settings.json")
	c, err := cfg.Load(path)
	if err != nil {
		return nil, err
	}
	if err := c.BindStruct(&settings); err != nil {
		return nil, err
	}
	settingsPath = path
	Settings = &settings

	if debug {
		// Never dump settings.json verbatim: it holds notification secrets
		// and the sealed GitHub token. Log a redacted summary instead.
		printRedactedSettings()
	}

	return &settings, nil
}

func InitLogger(conf *Configuration) error {
	if conf.Log.LogFile == "" {
		if conf.Server.DataDir != "" {
			conf.Log.LogFile = filepath.Join(conf.Server.DataDir, "app.log")
		} else {
			conf.Log.LogFile = filepath.Join(cfg.AppDataDir(), "app.log")
		}
	}
	log.AddFileOutput(conf.Log.LogFile)
	ApplyLogLevel()
	return nil
}

// ApplyLogLevel sets the application log level from the configuration and the
// debug mode setting. It is called at startup and again whenever the debug
// mode setting changes, so toggling it takes effect without a restart. Debug
// mode always wins: the engine gets RUST_LOG=debug, so atvloadly logs at debug
// too. Otherwise the configured level (info by default, trace when verbose) is
// used.
func ApplyLogLevel() {
	level := "info"
	if Config != nil && Config.Log.Level != "" {
		level = Config.Log.Level
	}
	if Settings != nil && Settings.Advanced.DebugMode {
		level = "debug"
	}
	switch level {
	case "trace":
		log.SetTraceLevel()
	case "debug":
		log.SetDebugLevel()
	default:
		log.SetInfoLevel()
	}
}

func InitDb(conf *Configuration) error {
	if conf.Db.Path == "" {
		conf.Db.Path = conf.Server.DataDir
	}
	if conf.Db.Path == "" {
		conf.Db.Path = cfg.AppDataDir()
	}
	if err := db.Open(conf.Db).AutoMigrate(&model.InstalledApp{}, &model.SigningIdentity{}, &model.SavedSource{}, &model.AccountProfile{}, &model.AppBackup{}); err != nil {
		return err
	}
	if err := dropPasswordColumn(); err != nil {
		log.Err(err).Msg("Failed to remove the stored Apple ID passwords")
	}

	return nil
}

// dropPasswordColumn removes the column that held the Apple ID password of each
// app before v0.3.0. SQLite leaves old values in the file, so the file is rebuilt
// as well. That needs free disk space: the column goes last, so that the next
// start tries again.
func dropPasswordColumn() error {
	store := db.Store()
	if !store.Migrator().HasColumn(&model.InstalledApp{}, "password") {
		return nil
	}
	for _, statement := range []string{
		"UPDATE installed_apps SET password = ''",
		"VACUUM",
		"ALTER TABLE installed_apps DROP COLUMN password",
	} {
		if err := store.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

func InitLanguage(lang string) {
	i18n.SetLanguage(lang)
}

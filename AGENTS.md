# Agent Guidelines for atvloadly

> This file provides instructions for AI coding agents working in this repository.

## Project Overview

atvloadly is a Go-based web service for sideloading apps onto Apple TV devices. It uses:
- **Backend**: Go 1.27.x with Fiber web framework
- **Frontend**: Vue.js 3 + Vite + TailwindCSS
- **Database**: SQLite with GORM
- **External Tools**: PlumeImpactor (`plumesign` CLI) for IPA signing

## Build Commands

The service builds with `CGO_ENABLED=0` (all dependencies are pure Go; lzfse
decoding goes through the purego-based bitxeno/lzfse-go). The `pkg/bom`
directory is a self-contained nested Go module (vendored from
github.com/bitxeno/bom), wired into the main module via a self replace in
go.mod.

```bash
# Build the Go binary
CGO_ENABLED=0 go build -o atvloadly main.go

# Build for specific platform
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o build/atvloadly-linux-amd64 main.go

# Run locally with debug mode
go run main.go server --config ./docs/config.yaml.example --debug

# Run with hot reload (requires air)
air

# Build frontend (required before Go build)
cd ./web/static && npm install && npm run build
```

## Test Commands

```bash
# Run all tests
go test ./...

# Run tests with coverage
go test -coverprofile=coverage.txt -covermode=atomic ./...

# Run a single test
go test -run TestCommand_CombinedOutput ./internal/exec/

# Run tests for specific package
go test ./internal/service/
```

## Lint Commands

**MANDATORY**: Run `golangci-lint` before every commit (see
[Git Commit Messages](#git-commit-messages)).

```bash
# Run golangci-lint (used in CI)
golangci-lint run --timeout=5m

# Format Go code
gofmt -w .

# Tidy modules
go mod tidy
```

## Code Style Guidelines

### Import Order
1. Standard library imports
2. Third-party imports (alphabetical)
3. Local imports (`github.com/bitxeno/atvloadly/...`)

### Error Handling
- Use `pkg/errors` or `go-errors/errors` for stack traces
- Wrap errors with context: `errors.Wrap(err, "context")`
- Check error handling in tests with `t.Errorf()`

### Naming Conventions
- **Exported**: PascalCase (e.g., `InstallManager`, `GetDevices()`)
- **Unexported**: camelCase (e.g., `quietMode`, `outputStdout`)
- **Constants**: CamelCase or PascalCase (e.g., `AppName`, `ErrCommandTimeout`)
- **Interfaces**: Noun with -er suffix (e.g., `Writer`, `Handler`)

### API Responses
All HTTP responses use consistent JSON wrappers:
```go
// Success
c.Status(http.StatusOK).JSON(apiSuccess(data))

// Error
c.Status(http.StatusOK).JSON(apiError("error message"))
```

### Comments
- **MANDATORY**: All code comments must be written in English
- Use Go-style comments: `// Comment text`
- Document exported functions, types, and packages

### Logging
- Use `rs/zerolog` via `internal/log/` package
- Log levels: `info` (default), `debug`, `trace`
- Enable debug with `--debug` flag

### Database (GORM)
- Models in `internal/model/`
- Auto-migration in `internal/app/bootstrap.go`
- Use struct tags for JSON and DB: `json:"field" gorm:"column:field"`

### Configuration
- YAML config via `koanf`: `internal/app/config.go`
- Runtime settings in JSON: `internal/app/settings.go`
- Default data directory: `~/.config` or `/data` in Docker

### WebSocket Endpoints
- `/ws/install` - Installation progress
- `/ws/pair` - Device pairing
- `/ws/login` - Login workflow

### Key File Locations
- Router: `web/router.go`
- API result helpers: `web/api_result.go`
- Device manager: `internal/manager/device_manager.go`
- Install manager: `internal/manager/install_manager.go`
- Models: `internal/model/`

## Security Considerations

- Filter sensitive data (passwords) from logs
- Container requires `--privileged` for USB access

## Git Commit Messages

**MANDATORY**: Run `golangci-lint` before every commit and fix all reported
issues. CI runs it on every push, so committing unlinted code breaks the build.

```bash
golangci-lint run --timeout=5m
```

**MANDATORY**: Use Conventional Commits specification:

```
<type>(<scope>): <description>

[optional body]

[optional footer(s)]
```

### Types
- `feat`: New feature
- `fix`: Bug fix
- `docs`: Documentation only changes
- `style`: Code style changes (formatting, semicolons, etc.)
- `refactor`: Code refactoring
- `perf`: Performance improvements
- `test`: Adding or correcting tests
- `chore`: Build process or auxiliary tool changes

### Examples
```
feat(device): add wireless device scanning support

fix(install): resolve timeout issue during IPA installation

docs(readme): update installation instructions
```

### Pull Request Titles

**MANDATORY**: PR titles follow the same Conventional Commits format and types
as commit messages above. Squash merges reuse the PR title as the commit
subject, so a non-conventional title is dropped from the changelog. Enforced by
`.github/workflows/pr-title.yml`.

## Platforms

- **Docker server**: Linux/OpenWrt (requires `avahi-daemon` for device discovery and `usbmuxd2` for iOS device communication)
- **Desktop app** (`desktop/`): macOS 12+ and Windows 10/11 (x64 / arm64); bundles the server and plumesign, no Docker or `avahi-daemon` needed
- On non-Linux targets the device manager discovers Apple TV over mDNS (`internal/manager/device_manager_mdns.go`) instead of D-Bus/avahi
- The desktop app imports the root server module, so changes to system-related resources must keep both desktop platforms working (see [System-Related Resources](#system-related-resources))

## System-Related Resources

**MANDATORY**: Any change to system-related resources must consider compatibility with `desktop/` on macOS and Windows. The root module's `internal/*` packages are compiled into the desktop app (imported through the `replace` directives in `desktop/app/go.mod`), which ships on macOS 12+ and Windows 10/11 for amd64 and arm64. Do not validate such changes only against the Linux Docker server or the current host OS.

System-related resources include, but are not limited to:

- **Paths and directories**: data, config and temp directories; lockdown, pairing and plumesign data directories; file names and extensions (for example `plumesign.exe`); path separators; case-insensitive filesystems; paths containing spaces. Reuse the existing helpers (`app.TempDir()`, `app.PlumesignTempDir()`, `app.SideloadDataDir()`, `app.LockdownDir()`, `cfg.DefaultConfigDir()`) instead of hard-coding Linux paths such as `/tmp`, `/data` or `~/.config`. The desktop app stores its data in `~/Library/Application Support/atvloadly` (macOS) or `%APPDATA%\atvloadly` (Windows) with `config.yaml` there, and `plumesign` writes under `%APPDATA%\PlumeImpactor` on Windows.
- **Filesystem semantics**: advisory locking (`flock` vs `LockFileEx`), atomic replace/rename, removing or renaming files another process still has open, symlink handling, and permissions/executable bits (which have no effect on Windows).
- **Processes and executables**: how child processes are located and launched, `.exe` suffixes, PATH lookup for bundled resources, and console-window suppression for children of the Windows GUI app (`internal/exec`). Shutdown, signals and single-instance behavior also differ between macOS and Windows.
- **OS integration**: tray/menu bar, open at login, browser/editor launching, embedded resources and icons, code signing, notarization, Gatekeeper and SmartScreen. Desktop packaging lives in `desktop/app` (`mygo.config.ts`, `resources/`, locale sync).
- **Platform-specific implementations**: add or update build-tagged files in the owning package following the existing pattern (`internal/cfg/cfg_{darwin,linux,windows}.go`, `internal/signing/lockfile_{unix,windows}.go`, `internal/exec/command_{windows,other}.go`, avahi vs mDNS device managers). Update every affected platform in the same change instead of adding fallbacks or compatibility layers for the old behavior.

# Agreement

• Do not preserve backward compatibility. Remove obsolete paths instead of
adding compatibility layers, fallbacks, or migrations.
- Choose the simplest implementation that fully meets the current
requirements. Avoid speculative abstractions, configuration,and
indirection.
- Grow the system in layers. Start from the smallest version that works end
to end, and add each new capability on top of a product that already
works. Never trade a working product for unfinished complexity.
- Keep components modular and concerns clearly separated.
- Prefer established, wel1-maintained libraries when they reduce overall
complexity or improve reliability. Do not reimplement common
functionality without a clear reason.
- Lean on the dependencies already in the project before writing your own
implementation or adding packages. Do not assume a library lacks a
capability without checking its documentation and types.
- Make architectural decisions for the long term. Do not accept a stopgap
that only works for now and is meant to be replaced later.
- Study how established products solve the problem
before designing a solution. Adopt their proven
patterns and conventions rather than inventing
an approach from scratch.
- No evidence, no code changes. Never fix bugs by guessing.

package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/i18n"
	"github.com/bitxeno/atvloadly/internal/ipa"
	"github.com/bitxeno/atvloadly/internal/manager"
	mcpserver "github.com/bitxeno/atvloadly/internal/mcp"
	"github.com/bitxeno/atvloadly/internal/model"
	"github.com/bitxeno/atvloadly/internal/notify"
	"github.com/bitxeno/atvloadly/internal/release"
	"github.com/bitxeno/atvloadly/internal/service"
	"github.com/bitxeno/atvloadly/internal/signing"
	"github.com/bitxeno/atvloadly/internal/signing/appcheck"
	"github.com/bitxeno/atvloadly/internal/task"
	"github.com/bitxeno/atvloadly/internal/utils"
	"github.com/gofiber/contrib/websocket"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
	"github.com/gofiber/fiber/v2/middleware/filesystem"
	"github.com/robfig/cron/v3"
)

func route(fi *fiber.App) {
	mcpHandler := adaptor.HTTPHandler(mcpserver.NewHTTPHandler())
	fi.All("/mcp", mcpHandler)
	fi.All("/mcp/*", mcpHandler)

	fi.Use("/", preventDocumentCaching)
	fi.Use("/", filesystem.New(filesystem.Config{
		Root: http.FS(StaticAssets()),
	}))

	// Health check endpoint (no /api prefix)
	// Returns 503 if any enabled apps are expired, 200 if healthy
	fi.Get("/healthcheck", func(c *fiber.Ctx) error {
		hasExpired, err := service.HasExpiredApps()
		if err != nil {
			return c.Status(http.StatusServiceUnavailable).JSON(apiError("failed to check app status"))
		}

		if hasExpired {
			return c.Status(http.StatusServiceUnavailable).JSON(apiSuccess(map[string]interface{}{
				"status": "unhealthy",
				"time":   time.Now().Unix(),
			}))
		}

		return c.Status(http.StatusOK).JSON(apiSuccess(map[string]interface{}{
			"status": "healthy",
			"time":   time.Now().Unix(),
		}))
	})
	fi.Use("/ws", func(c *fiber.Ctx) error {
		// IsWebSocketUpgrade returns true if the client
		// requested upgrade to the WebSocket protocol.
		if websocket.IsWebSocketUpgrade(c) {
			c.Locals("allowed", true)
			return c.Next()
		}
		return fiber.ErrUpgradeRequired
	})
	fi.Get("/ws/pair", websocket.New(service.HandlePairMessage))
	fi.Get("/ws/install", websocket.New(service.HandleInstallMessage))
	fi.Get("/ws/login", websocket.New(service.HandleLoginMessage))
	fi.Get("/ws/tools/scan", websocket.New(service.HandleScanMessage))
	fi.Get("/apps/:id/icon", func(c *fiber.Ctx) error {
		id := utils.MustParseInt(c.Params("id"))

		t, err := service.GetApp(uint(id))
		if err != nil {
			return c.Status(http.StatusNotFound).SendString(err.Error())
		}

		// Show the custom icon when the app has one and its file is still
		// readable; otherwise fall back to the IPA icon. Both are restricted
		// to icons stored with the installed app.
		icon, err := service.ResolveAppDisplayIconPath(*t)
		if err != nil {
			return c.Status(http.StatusNotFound).SendString("")
		}
		return c.Status(http.StatusOK).SendFile(icon, false)
	})
	fi.Get("/apps/:id/custom-icon", func(c *fiber.Ctx) error {
		id := utils.MustParseInt(c.Params("id"))

		t, err := service.GetApp(uint(id))
		if err != nil {
			return c.Status(http.StatusNotFound).SendString(err.Error())
		}

		// Only the custom icon stored with an installed app is served.
		icon, err := service.ResolveAppIconPath(t.CustomIconPath)
		if err != nil {
			return c.Status(http.StatusNotFound).SendString("")
		}
		return c.Status(http.StatusOK).SendFile(icon, false)
	})
	fi.Get("/apps/:id/log", func(c *fiber.Ctx) error {
		id := utils.MustParseInt(c.Params("id"))

		path := filepath.Join(app.Config.Server.DataDir, "log", fmt.Sprintf("task_%d.log", id))
		c.Set("Cache-Control", "no-cache, no-store, must-revalidate;")
		c.Set("pragma", "no-cache")
		return c.Status(http.StatusOK).SendFile(path, false)

	})

	// API route
	api := fi.Group("/api")
	registerSigningRoutes(api)
	api.Get("/hello", func(c *fiber.Ctx) error {
		return c.SendString("hello world.")
	})
	api.Post("/lang/sync", func(c *fiber.Ctx) error {
		lang := c.Query("lang")
		accept := c.Get("Accept-Language")
		if lang != "" {
			service.SetLanguage(lang)
		} else {
			service.SetLanguage(accept)
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(i18n.Localize("language")))
	})
	api.Get("/version", func(c *fiber.Ctx) error {
		return c.Status(http.StatusOK).JSON(apiSuccess(app.Version))
	})
	api.Get("/version/latest", func(c *fiber.Ctx) error {
		return c.Status(http.StatusOK).JSON(apiSuccess(release.Latest()))
	})
	api.Get("/settings", func(c *fiber.Ctx) error {
		return c.Status(http.StatusOK).JSON(apiSuccess(safeSettings()))
	})

	api.Get("/accounts", func(c *fiber.Ctx) error {
		accounts, err := service.GetAppleAccounts()
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}

		return c.Status(http.StatusOK).JSON(apiSuccess(accounts.Accounts))
	})

	api.Post("/accounts/logout", func(c *fiber.Ctx) error {
		var req struct {
			Email string `json:"email"`
		}
		if err := c.BodyParser(&req); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument"))
		}

		if err := service.LogoutAppleAccount(req.Email); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Post("/accounts/nickname", func(c *fiber.Ctx) error {
		var req struct {
			Email    string `json:"email"`
			Nickname string `json:"nickname"`
		}
		if err := c.BodyParser(&req); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument"))
		}
		if err := service.SetAccountNickname(req.Email, req.Nickname); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Get("/accounts/devices", func(c *fiber.Ctx) error {
		email := c.Query("email")
		if email == "" {
			return c.Status(http.StatusOK).JSON(apiError("email is required"))
		}
		devices, err := manager.GetAccountDevices(email)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(devices))
	})

	api.Get("/accounts/appids", func(c *fiber.Ctx) error {
		email := c.Query("email")
		if email == "" {
			return c.Status(http.StatusOK).JSON(apiError("email is required"))
		}
		appIDs, err := service.GetAccountAppIDs(email)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(appIDs))
	})

	// Deleting an App ID signs in to Apple, so it is a synchronous call: the
	// answer reports whether it was removed.
	api.Post("/accounts/appids/delete", func(c *fiber.Ctx) error {
		var req struct {
			Email   string `json:"email"`
			AppIDID string `json:"app_id_id"`
		}
		if err := c.BodyParser(&req); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument"))
		}
		if err := manager.DeleteAppID(strings.TrimSpace(req.Email), strings.TrimSpace(req.AppIDID)); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Post("/accounts/devices/delete", func(c *fiber.Ctx) error {
		var req struct {
			Email    string `json:"email"`
			DeviceID string `json:"deviceId"`
		}
		if err := c.BodyParser(&req); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument"))
		}
		if err := manager.DeleteAccountDevice(req.Email, req.DeviceID); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Get("/certificates", func(c *fiber.Ctx) error {
		email := c.Query("email")
		if email == "" {
			return c.Status(http.StatusOK).JSON(apiError("email is required"))
		}
		certs, err := manager.GetCertificates(email)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(certs))
	})

	api.Post("/certificates/revoke", func(c *fiber.Ctx) error {
		var req struct {
			Email        string `json:"email"`
			SerialNumber string `json:"serialNumber"`
		}
		if err := c.BodyParser(&req); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument"))
		}
		if err := manager.RevokeCertificate(req.Email, req.SerialNumber); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Post("/certificates/export", func(c *fiber.Ctx) error {
		var req struct {
			Email    string `json:"email"`
			Password string `json:"password"`
			TeamID   string `json:"teamId"`
		}
		if err := c.BodyParser(&req); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument"))
		}

		content, err := manager.ExportCertificate(req.Email, req.Password)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Export failed: " + err.Error()))
		}

		c.Set("Content-Disposition", "attachment; filename=atvloadly.p12")
		c.Set("Content-Type", "application/x-pkcs12")
		return c.Send(content)
	})

	api.Post("/certificates/import", func(c *fiber.Ctx) error {
		email := c.FormValue("email")
		password := c.FormValue("password")
		if _, err := c.FormFile("file"); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("No file uploaded"))
		}

		// The P12 is decoded in process; it is never written to disk. The
		// import reports a stable signing code when the file cannot be used.
		p12, err := readSigningUpload(c, "file", "P12", signing.MaxP12Size)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiSigningError(err))
		}

		if err := manager.ImportCertificate(email, password, p12); err != nil {
			return c.Status(http.StatusOK).JSON(apiSigningError(err))
		}

		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Post("/settings/:key", func(c *fiber.Ctx) error {
		key := c.Params("key")
		if key == "update" {
			return saveUpdateSettings(c)
		}

		var settings app.SettingsConfiguration
		if err := c.BodyParser(&settings); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument. error: " + err.Error()))
		}

		switch key {
		case "notification":
			app.Settings.Notification = settings.Notification
		case "network":
			app.Settings.Network = settings.Network
		case "advanced":
			app.Settings.Advanced = settings.Advanced
			// Apply the new debug mode to the running process immediately.
			app.ApplyLogLevel()
		case "task":
			if _, err := cron.ParseStandard(settings.Task.CrodTime); err != nil {
				errMsg := fmt.Sprintf("invalid time format: %s", err.Error())
				return c.Status(http.StatusOK).JSON(apiError(errMsg))
			}
			app.Settings.Task = settings.Task
			if err := task.ReloadTask(); err != nil {
				errMsg := fmt.Sprintf("invalid time format: %s", err.Error())
				return c.Status(http.StatusOK).JSON(apiError(errMsg))
			}
		}

		app.SaveSettings()
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Get("/devices", func(c *fiber.Ctx) error {
		manager.ReloadDevices()

		devices, err := manager.GetDevices()
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		} else {
			return c.Status(http.StatusOK).JSON(apiSuccess(devices))
		}
	})

	api.Get("/devices/:id", func(c *fiber.Ctx) error {
		id := c.Params("id")
		if device, ok := manager.GetDeviceDetail(id); ok {
			return c.Status(http.StatusOK).JSON(apiSuccess(device))
		}

		return c.Status(http.StatusOK).JSON(apiError("device not found"))
	})

	// Delete a connected device: clears its pairing material (pairing files and
	// lockdown record) and drops it from the list. Works for any connected
	// device, whether it was added manually or discovered on the network.
	api.Post("/devices/:id/delete", func(c *fiber.Ctx) error {
		id := c.Params("id")
		if err := service.DeleteDevice(id); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Post("/devices/:id/mountimage", func(c *fiber.Ctx) error {
		id := c.Params("id")

		if err := service.MountDeveloperDiskImage(c.Context(), id); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		} else {
			return c.Status(http.StatusOK).JSON(apiSuccess("success"))
		}
	})

	api.Post("/devices/:id/screenshot", func(c *fiber.Ctx) error {
		id := c.Params("id")

		data, err := service.TakeDeviceScreenshot(c.Context(), id)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(map[string]string{
			"type": "screenshot",
			"data": data,
		}))
	})

	// Download support for in-app WebViews (notably on iOS). Those WebViews
	// hand blob:/data: URLs to the host app, which only offers to "open an
	// external app", so the client posts the preview it is already showing and
	// this same request answers with that image as a file attachment. Nothing
	// is stored: the response is the download.
	api.Post("/devices/screenshot/download", func(c *fiber.Ctx) error {
		data, err := service.DecodeScreenshotDownload(c.FormValue("data"))
		if err != nil {
			return c.Status(http.StatusBadRequest).SendString(err.Error())
		}

		filename := manager.ScreenshotFilename(time.Now())
		c.Set("Content-Type", "image/jpeg")
		c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		c.Set("Content-Length", fmt.Sprintf("%d", len(data)))
		c.Set("Cache-Control", "no-store")
		return c.Status(http.StatusOK).Send(data)
	})

	api.Post("/devices/:id/check/afc", func(c *fiber.Ctx) error {
		id := c.Params("id")

		if err := service.CheckAfcService(c.Context(), id); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		} else {
			return c.Status(http.StatusOK).JSON(apiSuccess("success"))
		}
	})

	api.Get("/scan", func(c *fiber.Ctx) error {
		manager.ScanDevices()

		devices, err := manager.GetDevices()
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		} else {
			return c.Status(http.StatusOK).JSON(apiSuccess(devices))
		}
	})

	api.Get("/scan/wireless", func(c *fiber.Ctx) error {
		timeout := 5
		if timeoutStr := c.Query("timeout"); timeoutStr != "" {
			if t := utils.MustParseInt(timeoutStr); t > 0 {
				timeout = t
			}
		}
		if timeout <= 0 {
			timeout = 5
		}
		if timeout > 10 {
			timeout = 10
		}

		// Detach the scan from the fasthttp request context: the scan owns
		// its own deadline so a recycled request context or a huge timeout
		// query can never hang the handler past the gateway's limit (502).
		scanCtx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
		defer cancel()

		devices, err := manager.ScanWirelessDevices(scanCtx, time.Duration(timeout)*time.Second)

		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		} else {
			return c.Status(http.StatusOK).JSON(apiSuccess(devices))
		}
	})

	api.Get("/reload", func(c *fiber.Ctx) error {
		manager.ReloadDevices()

		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Post("/pair", func(c *fiber.Ctx) error {
		devices, err := manager.GetDevices()
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		} else {
			return c.Status(http.StatusOK).JSON(apiSuccess(devices))
		}
	})

	api.Post("/pair/import", func(c *fiber.Ctx) error {
		file, err := c.FormFile("file")
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError("No file uploaded"))
		}

		// Read file contents
		src, err := file.Open()
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Failed to open uploaded file"))
		}
		defer func() {
			_ = src.Close()
		}()

		data, err := io.ReadAll(src)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Failed to read file content"))
		}

		ip := c.FormValue("ip")
		port := c.FormValue("port")
		manual := c.FormValue("manual") == "true"

		// Call manager to process the file
		if err := service.ImportPairingFile(ip, port, manual, data); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}

		return c.Status(http.StatusOK).JSON(apiSuccess("success"))
	})

	// Discover the _remotepairing tunnel port for a manually entered iPhone IP.
	// Used by the add-device page to validate a pairing file over the tunnel.
	api.Get("/pair/tunnel-port", func(c *fiber.Ctx) error {
		ip := strings.TrimSpace(c.Query("ip"))
		if !manager.IsManualDeviceAddr(ip) {
			return c.Status(http.StatusOK).JSON(apiError("invalid ip"))
		}

		// A full-range sweep over a slow overlay can take longer than the
		// earlier 20s budget, which cut off scans that would have succeeded;
		// 30s covers the whole range on a relay path.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		port, info, err := manager.DiscoverManualTunnelPort(ctx, ip, nil)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		result := map[string]interface{}{"port": port}
		if info != nil {
			result["name"] = info.DeviceName
			result["model"] = info.Model
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(result))
	})

	api.Post("/upload", func(c *fiber.Ctx) error {
		form, _ := c.MultipartForm()
		files := form.File["files"]

		result := []model.IpaFile{}
		saveDir := filepath.Join(app.Config.Server.DataDir, "tmp")
		if err := os.MkdirAll(saveDir, os.ModePerm); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("failed to create directory :" + saveDir))
		}
		for _, file := range files {
			timestamp := time.Now().UnixMicro()
			name := service.GetValidName(utils.FileNameWithoutExt(file.Filename))
			dstName := fmt.Sprintf("%s_%d%s", name, timestamp, filepath.Ext(file.Filename))
			dst := filepath.Join(saveDir, dstName)

			// Upload the file to specific dst.
			if err := c.SaveFile(file, dst); err != nil {
				// Drop the partial file and everything saved earlier in
				// this request: the client never receives those paths.
				_ = os.Remove(dst)
				removeUploadArtifacts(result...)
				return c.Status(http.StatusOK).JSON(apiError(err.Error()))
			}

			ipaFile := model.IpaFile{
				Name: file.Filename,
				Path: dst,
			}

			parsed, err := ipa.ParseLocalIPA(dst)
			if err != nil {
				_ = os.Remove(dst)
				removeUploadArtifacts(result...)
				return c.Status(http.StatusOK).JSON(apiError(err.Error()))
			}

			ipaFile.Name = parsed.Name
			ipaFile.BundleIdentifier = parsed.BundleIdentifier
			ipaFile.Version = parsed.Version
			ipaFile.Icon = parsed.IconPath

			result = append(result, ipaFile)
		}

		return c.Status(http.StatusOK).JSON(apiSuccess(result))
	})

	api.Post("/custom-icon/upload", func(c *fiber.Ctx) error {
		icon, err := readSigningUpload(c, "file", "custom icon", service.MaxCustomIconUploadSize)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiSigningError(err))
		}
		path, err := service.SaveCustomIconUpload(icon)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiSigningError(err))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(map[string]string{"path": path}))
	})

	api.Post("/install", func(c *fiber.Ctx) error {
		account := strings.TrimSpace(c.FormValue("account"))
		ipaURL := strings.TrimSpace(c.FormValue("url"))
		deviceID := strings.TrimSpace(c.FormValue("device_id"))
		deviceType := strings.TrimSpace(c.FormValue("device_type"))
		if err := service.ValidateInstallDeviceType(deviceType); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		customName := strings.TrimSpace(c.FormValue("custom_name"))
		customIdentifier := strings.TrimSpace(c.FormValue("custom_identifier"))
		customIconPath := strings.TrimSpace(c.FormValue("custom_icon_path"))
		removeExt := c.FormValue("remove_extensions") == "true"

		if err := service.ValidateCustomName(customName); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		customIconPath, err := service.ResolveCustomIconPath(customIconPath)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiSigningError(err))
		}

		signingMode := model.SigningMode(strings.TrimSpace(c.FormValue("signing_mode")))
		if signingMode != "" && !signingMode.IsValid() {
			return c.Status(http.StatusOK).JSON(apiError(fmt.Sprintf("invalid signing_mode: %s", signingMode)))
		}
		signingMode = signingMode.OrDefault()
		var signingIdentityID uint
		allowMissingEntitlements := false
		switch signingMode {
		case model.SigningModeAppleID:
			if account == "" {
				return c.Status(http.StatusOK).JSON(apiError("account is required"))
			}
			// The installation is queued: an invalid identifier is refused now.
			if customIdentifier != "" {
				if err := appcheck.ValidateBundleIdentifier(customIdentifier); err != nil {
					return c.Status(http.StatusOK).JSON(apiSigningError(err))
				}
			}
		case model.SigningModeExternalCertificate:
			if account != "" {
				return c.Status(http.StatusOK).JSON(apiError("account must be empty with an external signing certificate"))
			}
			id, err := strconv.ParseUint(strings.TrimSpace(c.FormValue("signing_identity_id")), 10, 64)
			if err != nil || id == 0 {
				return c.Status(http.StatusOK).JSON(apiError("signing_identity_id is required"))
			}
			if _, err := service.GetSigningIdentity(uint(id)); err != nil {
				return c.Status(http.StatusOK).JSON(apiSigningError(err))
			}
			// The installation is queued: an invalid identifier is refused now.
			if customIdentifier != "" {
				if err := appcheck.ValidateBundleIdentifier(customIdentifier); err != nil {
					return c.Status(http.StatusOK).JSON(apiSigningError(err))
				}
			}
			signingIdentityID = uint(id)
			allowMissingEntitlements = c.FormValue("allow_missing_entitlements") == "true"
		}

		var ipaPath string
		var ipaName string

		file, err := c.FormFile("file")
		if err == nil {
			saveDir := filepath.Join(app.Config.Server.DataDir, "tmp")
			if err := os.MkdirAll(saveDir, os.ModePerm); err != nil {
				return c.Status(http.StatusOK).JSON(apiError("failed to create directory: " + saveDir))
			}
			timestamp := time.Now().UnixMicro()
			name := service.GetValidName(utils.FileNameWithoutExt(file.Filename))
			dstName := fmt.Sprintf("%s_%d%s", name, timestamp, filepath.Ext(file.Filename))
			dst := filepath.Join(saveDir, dstName)

			if err := c.SaveFile(file, dst); err != nil {
				// The client never receives this path: drop the partial file.
				_ = os.Remove(dst)
				return c.Status(http.StatusOK).JSON(apiError(err.Error()))
			}
			ipaPath = dst
			ipaName = file.Filename
		} else if ipaURL != "" {
			ipaPath = ipaURL
			if parsed, err := url.Parse(ipaURL); err == nil && parsed.Path != "" {
				ipaName = path.Base(parsed.Path)
			}
		} else {
			return c.Status(http.StatusOK).JSON(apiError("either file upload or url parameter is required"))
		}

		manager.ReloadDevices()
		devices, err := manager.GetDevices()
		if err != nil {
			// The uploaded files never reach a task: clean them here.
			manager.CleanUploadTempFiles(ipaPath, customIconPath)
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		selectedDevice, err := service.SelectInstallDevice(devices, deviceID, deviceType)
		if err != nil {
			manager.CleanUploadTempFiles(ipaPath, customIconPath)
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}

		appModel := model.InstalledApp{
			IpaName:                  ipaName,
			IpaPath:                  ipaPath,
			Device:                   selectedDevice.Name,
			DeviceClass:              selectedDevice.DeviceClass,
			UDID:                     selectedDevice.UDID,
			Account:                  account,
			Enabled:                  true,
			CustomName:               customName,
			RemoveExtensions:         removeExt,
			SigningMode:              signingMode,
			SigningIdentityID:        signingIdentityID,
			AllowMissingEntitlements: allowMissingEntitlements,
			CustomIdentifier:         customIdentifier,
			CustomIconPath:           customIconPath,
		}

		if task.StartInstallApps([]model.InstalledApp{appModel}, true) == 0 {
			// Nothing was queued (duplicate or full queue): the uploaded
			// files have no task to clean them.
			manager.CleanUploadTempFiles(ipaPath, customIconPath)
			return c.Status(http.StatusOK).JSON(apiError("install task was not queued, please retry"))
		}

		return c.Status(http.StatusOK).JSON(apiSuccess(map[string]interface{}{
			"status":              "installing",
			"message":             "Install task queued",
			"device":              selectedDevice.Name,
			"udid":                selectedDevice.UDID,
			"account":             account,
			"signing_mode":        signingMode,
			"signing_identity_id": signingIdentityID,
			"custom_identifier":   customIdentifier,
			"custom_icon_path":    customIconPath,
		}))
	})

	api.Get("/apps", func(c *fiber.Ctx) error {
		apps, err := service.GetAppList()
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		} else {
			return c.Status(http.StatusOK).JSON(apiSuccess(apps))
		}
	})

	api.Get("/sources/preview", func(c *fiber.Ctx) error {
		preview, err := service.PreviewSource(c.Query("kind"), c.Query("url"), c.Query("device_class"), c.Query("prerelease") == "true")
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(preview))
	})

	api.Post("/sources/download", func(c *fiber.Ctx) error {
		var req struct {
			Kind    string `json:"kind"`
			URL     string `json:"url"`
			BuildID string `json:"build_id"`
		}
		if err := c.BodyParser(&req); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument. error: " + err.Error()))
		}

		ipaFile, err := service.DownloadSourceBuild(req.Kind, req.URL, req.BuildID)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(ipaFile))
	})

	api.Get("/sources/saved", func(c *fiber.Ctx) error {
		sources, err := service.GetSavedSources()
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(sources))
	})

	api.Post("/sources/saved", func(c *fiber.Ctx) error {
		var req struct {
			URL string `json:"url"`
		}
		if err := c.BodyParser(&req); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument. error: " + err.Error()))
		}

		saved, err := service.AddSavedSource(req.URL)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(saved))
	})

	api.Post("/sources/saved/:id/delete", func(c *fiber.Ctx) error {
		id := utils.MustParseInt(c.Params("id"))

		if err := service.DeleteSavedSource(uint(id)); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Get("/sources/catalog", func(c *fiber.Ctx) error {
		catalog, err := service.GetSourceCatalog(c.Query("device_class"))
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(catalog))
	})

	api.Post("/sources/check", func(c *fiber.Ctx) error {
		tracked, err := service.GetTrackedAppList()
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		service.CheckSourceUpdates(tracked)

		apps, err := service.GetAppList()
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(apps))
	})

	api.Get("/apps/installing", func(c *fiber.Ctx) error {
		return c.Status(http.StatusOK).JSON(apiSuccess(task.GetCurrentInstallingApps()))
	})

	api.Get("/apps/refresh", func(c *fiber.Ctx) error {
		// wait a moment to ensure device connected
		time.Sleep(5 * time.Second)

		devices, err := manager.GetDevices()
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		for _, device := range devices {
			if err := task.RefreshDeviceApps(device); err != nil {
				return c.Status(http.StatusOK).JSON(apiError(err.Error()))
			}
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Post("/apps/:id/delete", func(c *fiber.Ctx) error {
		id := utils.MustParseInt(c.Params("id"))
		if task.IsInstalling(uint(id)) {
			return c.Status(http.StatusOK).JSON(apiError("app is installing"))
		}

		ok, err := service.DeleteApp(uint(id))
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		} else {
			return c.Status(http.StatusOK).JSON(apiSuccess(ok))
		}
	})

	api.Post("/apps/:id/refresh", func(c *fiber.Ctx) error {
		id := utils.MustParseInt(c.Params("id"))

		t, err := service.GetApp(uint(id))
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}

		// A refresh normally revokes nothing. The home page may retry a refresh
		// that stopped at the certificate limit with one certificate serial the
		// user picked, the same one-shot authorization the install page sends.
		var req struct {
			RevokeCertificateSerial string `json:"revoke_certificate_serial"`
		}
		if len(c.Body()) > 0 {
			if err := c.BodyParser(&req); err != nil {
				return c.Status(http.StatusOK).JSON(apiError("invalid request body"))
			}
		}
		if t.IsExternalSigning() {
			req.RevokeCertificateSerial = ""
		}
		if err := service.ValidateRevokeCertificateSerial(req.RevokeCertificateSerial); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		t.RevokeCertificateSerial = req.RevokeCertificateSerial

		task.RefreshApp(*t)
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Post("/apps/:id/reinstall", func(c *fiber.Ctx) error {
		id := utils.MustParseInt(c.Params("id"))

		t, err := service.GetApp(uint(id))
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}

		task.ReinstallApp(*t)
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	// /apps/capabilities reports whether the installed plumesign can back up,
	// uninstall and restore an app, so the home page hides the swap buttons on
	// an older engine instead of failing when they are clicked.
	api.Get("/apps/capabilities", func(c *fiber.Ctx) error {
		supported := manager.AppSwapSupported()
		return c.Status(http.StatusOK).JSON(apiSuccess(map[string]bool{
			"deactivate": supported,
			"activate":   supported,
		}))
	})

	// /apps/:id/swap-victim previews whether activating this app requires
	// swapping another app out to fit the free 3-app limit, and names that
	// app so the home page can confirm it with the user before anything runs.
	api.Get("/apps/:id/swap-victim", func(c *fiber.Ctx) error {
		id := utils.MustParseInt(c.Params("id"))
		t, err := service.GetApp(uint(id))
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		if t.IsExternalSigning() {
			return c.Status(http.StatusOK).JSON(apiError("an external-certificate app cannot be activated"))
		}
		victim, err := task.SwapVictimPreview(*t)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		if victim == nil {
			return c.Status(http.StatusOK).JSON(apiSuccess(nil))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(map[string]any{
			"id":            victim.ID,
			"ipa_name":      victim.DisplayName(),
			"bundle_id":     victim.BundleIdentifier,
			"refreshed_date": victim.RefreshedDate,
		}))
	})

	api.Post("/apps/:id/deactivate", func(c *fiber.Ctx) error {
		id := utils.MustParseInt(c.Params("id"))
		if task.IsInstalling(uint(id)) {
			return c.Status(http.StatusOK).JSON(apiError("app is installing"))
		}

		t, err := service.GetApp(uint(id))
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		if t.IsExternalSigning() {
			return c.Status(http.StatusOK).JSON(apiError("an external-certificate app cannot be deactivated"))
		}

		if task.DeactivateApp(*t) == 0 {
			return c.Status(http.StatusOK).JSON(apiError("app is already being operated on"))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Post("/apps/:id/activate", func(c *fiber.Ctx) error {
		id := utils.MustParseInt(c.Params("id"))
		if task.IsInstalling(uint(id)) {
			return c.Status(http.StatusOK).JSON(apiError("app is installing"))
		}

		t, err := service.GetApp(uint(id))
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		if t.IsExternalSigning() {
			return c.Status(http.StatusOK).JSON(apiError("an external-certificate app cannot be activated"))
		}

		// An activation may stop at the account's certificate limit; the home
		// page retries with one certificate serial the user picked, the same
		// one-shot authorization a refresh sends. swap_victim_id pins the app
		// the user confirmed swapping out to free a slot; zero lets the worker
		// pick the stalest one.
		var req struct {
			RevokeCertificateSerial string `json:"revoke_certificate_serial"`
			SwapVictimID            uint   `json:"swap_victim_id"`
		}
		if len(c.Body()) > 0 {
			if err := c.BodyParser(&req); err != nil {
				return c.Status(http.StatusOK).JSON(apiError("invalid request body"))
			}
		}
		if err := service.ValidateRevokeCertificateSerial(req.RevokeCertificateSerial); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}

		if task.ActivateApp(*t, req.RevokeCertificateSerial, req.SwapVictimID) == 0 {
			return c.Status(http.StatusOK).JSON(apiError("app is already being operated on"))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Post("/apps/:id/source", func(c *fiber.Ctx) error {
		id := utils.MustParseInt(c.Params("id"))
		// A running update saves the source settings it was queued with.
		if task.IsInstalling(uint(id)) {
			return c.Status(http.StatusOK).JSON(apiError("app is installing"))
		}

		var in service.SourceInput
		if err := c.BodyParser(&in); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument. error: " + err.Error()))
		}

		t, err := service.LinkSource(uint(id), in)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(t))
	})

	api.Post("/apps/:id/source/delete", func(c *fiber.Ctx) error {
		id := utils.MustParseInt(c.Params("id"))
		if task.IsInstalling(uint(id)) {
			return c.Status(http.StatusOK).JSON(apiError("app is installing"))
		}

		if err := service.UntrackSource(uint(id)); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Post("/apps/:id/source/update", func(c *fiber.Ctx) error {
		id := utils.MustParseInt(c.Params("id"))
		if task.IsInstalling(uint(id)) {
			return c.Status(http.StatusOK).JSON(apiError("app is installing"))
		}

		var req struct {
			BuildID string `json:"build_id"`
			Filter  string `json:"filter"`
		}
		if len(c.Body()) > 0 {
			if err := c.BodyParser(&req); err != nil {
				return c.Status(http.StatusOK).JSON(apiError("Invalid argument. error: " + err.Error()))
			}
		}

		target, err := service.PrepareSourceUpdate(uint(id), req.BuildID, req.Filter)
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		if !task.UpdateApp(target) {
			return c.Status(http.StatusOK).JSON(apiError("app is already installing"))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(map[string]string{
			"status":     "installing",
			"version":    target.Source.Version,
			"build_name": target.Source.BuildName,
		}))
	})

	api.Get("/service/status", func(c *fiber.Ctx) error {
		status := service.GetServiceStatus()
		return c.Status(http.StatusOK).JSON(apiSuccess(status))
	})

	// Download latest Apple Music APK and place into PlumeImpactor lib directory (CoreADI update)
	api.Post("/settings/update/coreadi", func(c *fiber.Ctx) error {
		if err := service.UpdateCoreADI(); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("update failed: " + err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	// The accounts that have Anisette data stored, read from the engine. This
	// is the source for the reset list, so data left behind by a failed login
	// (an account missing from the account list) can still be reset.
	api.Get("/settings/anisette/accounts", func(c *fiber.Ctx) error {
		accounts, err := manager.AnisetteAccounts()
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(accounts))
	})

	// Reset one account's Anisette data through the engine; a new device
	// identity is generated the next time that account is used.
	api.Post("/settings/reset/anisette", func(c *fiber.Ctx) error {
		var req struct {
			Email string `json:"email"`
		}
		if err := c.BodyParser(&req); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument"))
		}
		if strings.TrimSpace(req.Email) == "" {
			return c.Status(http.StatusOK).JSON(apiError("email is required"))
		}
		if err := manager.ResetAnisette(req.Email); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("reset failed: " + err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	// Delete one account's leftover Anisette data directory through the engine.
	// Used for an account no longer in the account list, where a reset (which
	// regenerates a device identity on next login) does not apply.
	api.Post("/settings/remove/anisette", func(c *fiber.Ctx) error {
		var req struct {
			Email string `json:"email"`
		}
		if err := c.BodyParser(&req); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument"))
		}
		if strings.TrimSpace(req.Email) == "" {
			return c.Status(http.StatusOK).JSON(apiError("email is required"))
		}
		if err := manager.RemoveAnisette(req.Email); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("remove failed: " + err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	// The anisette server the engine provisions against; the server is empty
	// when the engine default is in effect.
	api.Get("/settings/anisette/server", func(c *fiber.Ctx) error {
		state, err := manager.AnisetteServer()
		if err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(state))
	})

	api.Post("/settings/anisette/server", func(c *fiber.Ctx) error {
		var req struct {
			Server string `json:"server"`
		}
		if err := c.BodyParser(&req); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument"))
		}
		if err := manager.SetAnisetteServer(req.Server); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
		return c.Status(http.StatusOK).JSON(apiSuccess(true))
	})

	api.Get("/notify/send", func(c *fiber.Ctx) error {
		title := c.Query("title")
		desc := c.Query("desc")

		if err := notify.Send(title, desc); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		} else {
			return c.Status(http.StatusOK).JSON(apiSuccess(true))
		}
	})

	api.Post("/notify/send/test", func(c *fiber.Ctx) error {
		var settings app.SettingsConfiguration
		if err := c.BodyParser(&settings); err != nil {
			return c.Status(http.StatusOK).JSON(apiError("Invalid argument. error: " + err.Error()))
		}

		if err := notify.SendWithConfig("atvloadly", "test message", settings); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		} else {
			return c.Status(http.StatusOK).JSON(apiSuccess(true))
		}
	})

}

// removeUploadArtifacts removes the temp files of already parsed uploads in a
// failed multi-file request. The client never receives those paths, so only
// the server can clean them.
func removeUploadArtifacts(files ...model.IpaFile) {
	for _, f := range files {
		_ = os.Remove(f.Path)
		_ = os.Remove(f.Icon)
	}
}

const documentCacheControl = "no-cache, no-store, must-revalidate"

func preventDocumentCaching(c *fiber.Ctx) error {
	if c.Method() == fiber.MethodGet || c.Method() == fiber.MethodHead {
		switch c.Path() {
		case "/", "/index.html":
			c.Set(fiber.HeaderCacheControl, documentCacheControl)
		}
	}

	return c.Next()
}

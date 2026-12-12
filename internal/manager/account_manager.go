package manager

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/exec"
	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/bitxeno/atvloadly/internal/model"
)

var accountManager = newAccountManager()

type AccountManager struct{}

func newAccountManager() *AccountManager {
	return &AccountManager{}
}

// GetAccounts reads account file and returns simplified account info.
// The accounts.json may be an array or an object; normalize both to a slice.
func (am *AccountManager) GetAccounts() (*model.Accounts, error) {
	path := filepath.Join(app.SideloadDataDir(), "accounts.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &model.Accounts{}, nil
		}
		return nil, err
	}

	var a model.Accounts
	if err := json.Unmarshal(data, &a); err != nil {
		return &model.Accounts{}, nil
	}

	// account status field is not in the file, need to set it to "valid"
	for key, account := range a.Accounts {
		account.Status = "valid"
		a.Accounts[key] = account
	}

	return &a, nil
}

func (am *AccountManager) LogoutAccount(email string) error {
	_, err := exec.NewCommand("plumesign", "account", "logout", "-u", email).
		WithDir(app.Config.Server.DataDir).
		WithEnv(GetRunEnvs()).
		CombinedOutput()
	if err != nil {
		log.Err(err).Msgf("Error logout account: %s", email)
		return err
	}
	return nil
}

func (am *AccountManager) GetAccountDevices(email string) ([]model.AccountDevice, error) {
	output, err := exec.NewCommand("plumesign", "account", "devices", "-u", email).
		WithDir(app.Config.Server.DataDir).
		WithEnv(GetRunEnvs()).
		CombinedOutput()
	if err != nil {
		log.Err(err).Msgf("Error getting devices for %s", email)
		return nil, err
	}

	var devices []model.AccountDevice
	content := string(output)
	blocks := strings.Split(content, "Device {")
	for _, block := range blocks {
		if strings.TrimSpace(block) == "" || strings.TrimSpace(block) == "[" || strings.TrimSpace(block) == "]" {
			continue
		}

		var dev model.AccountDevice

		// Helper to extract value
		extract := func(key string) string {
			re := regexp.MustCompile(key + `:\s*"([^"]+)"`)
			matches := re.FindStringSubmatch(block)
			if len(matches) > 1 {
				return matches[1]
			}
			return ""
		}

		dev.DeviceID = extract("device_id")
		dev.Name = extract("name")
		dev.DeviceNumber = extract("device_number")
		dev.DevicePlatform = extract("device_platform")
		dev.Status = extract("status")
		dev.DeviceClass = extract("device_class")

		// Expiration date is special: expiration_date: Some(\n 2026-01-08T14:30:04Z,\n ),
		reDate := regexp.MustCompile(`expiration_date:\s*Some\(\s*([^\s,]+)`)
		matchesDate := reDate.FindStringSubmatch(block)
		if len(matchesDate) > 1 {
			dev.ExpirationDate = matchesDate[1]
		}

		if dev.DeviceID != "" {
			devices = append(devices, dev)
		}
	}

	return devices, nil
}

// GetAccountAppIDs lists the App IDs of the account and its App ID budget.
func (am *AccountManager) GetAccountAppIDs(email string) (*model.AccountAppIDs, error) {
	output, err := exec.NewCommand("plumesign", "account", "app-ids", "-u", email, "--json").
		WithDir(app.Config.Server.DataDir).
		WithEnv(GetRunEnvs()).
		Output()
	if err != nil {
		log.Err(err).Msgf("Error getting app IDs for %s", email)
		return nil, err
	}
	return parseAccountAppIDs(output)
}

func parseAccountAppIDs(output []byte) (*model.AccountAppIDs, error) {
	var appIDs struct {
		TeamID            string `json:"team_id"`
		MaxQuantity       *int   `json:"max_quantity"`
		AvailableQuantity *int   `json:"available_quantity"`
		AppIDs            []struct {
			ID             string  `json:"id"`
			Identifier     string  `json:"identifier"`
			Name           *string `json:"name"`
			Platform       *string `json:"platform"`
			Wildcard       bool    `json:"wildcard"`
			ExpirationDate *string `json:"expiration_date"`
		} `json:"app_ids"`
	}
	if err := json.Unmarshal(output, &appIDs); err != nil {
		return nil, fmt.Errorf("parse app IDs: %w", err)
	}

	result := &model.AccountAppIDs{
		TeamID:            appIDs.TeamID,
		MaxQuantity:       appIDs.MaxQuantity,
		AvailableQuantity: appIDs.AvailableQuantity,
		AppIDs:            make([]model.AccountAppID, 0, len(appIDs.AppIDs)),
	}
	for _, v := range appIDs.AppIDs {
		result.AppIDs = append(result.AppIDs, model.AccountAppID{
			ID:             v.ID,
			Identifier:     v.Identifier,
			Name:           valueOf(v.Name),
			Platform:       valueOf(v.Platform),
			Wildcard:       v.Wildcard,
			ExpirationDate: valueOf(v.ExpirationDate),
		})
	}
	return result, nil
}

func valueOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// DeleteAppID removes one App ID from the team of the account. An App ID left
// behind by a removed app keeps occupying the App ID budget of the account.
// On a paid Apple Developer account deleting it frees the slot immediately, so
// a new App ID can be registered right away. A free (Personal Team) account
// keeps the App ID reserved until it expires after 7 days, so there deleting
// only clears the portal and does not free a slot. The call signs in to Apple,
// so the caller waits for it.
func (am *AccountManager) DeleteAppID(email, appIDID string) error {
	if email == "" || appIDID == "" {
		return fmt.Errorf("an account and an App ID are required")
	}
	_, err := exec.NewCommand("plumesign", "account", "delete-app-id", "-u", email, "--app-id-id", appIDID).
		WithDir(app.Config.Server.DataDir).
		WithEnv(GetRunEnvs()).
		CombinedOutput()
	if err != nil {
		log.Err(err).Msgf("Error deleting app ID %s for %s", appIDID, email)
		return err
	}
	return nil
}

func (am *AccountManager) DeleteAccountDevice(email, deviceID string) error {
	_, err := exec.NewCommand("plumesign", "account", "delete-device", "-u", email, "--device-id", deviceID).
		WithDir(app.Config.Server.DataDir).
		WithEnv(GetRunEnvs()).
		CombinedOutput()
	if err != nil {
		log.Err(err).Msgf("Error deleting device %s for %s", deviceID, email)
		return err
	}
	return nil
}

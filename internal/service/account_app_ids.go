package service

import (
	"regexp"
	"strings"

	"github.com/bitxeno/atvloadly/internal/manager"
	"github.com/bitxeno/atvloadly/internal/model"
)

// GetAccountAppIDs lists the App IDs of an Apple account with its App ID
// budget, and attributes each App ID to the installed apps that use it.
func GetAccountAppIDs(email string) (*model.AccountAppIDs, error) {
	appIDs, err := manager.GetAccountAppIDs(email)
	if err != nil {
		return nil, err
	}
	apps, err := GetAppList()
	if err != nil {
		return nil, err
	}
	attributeAppIDs(appIDs, apps, email)
	return appIDs, nil
}

// attributeAppIDs links the App IDs of the account to the installed apps
// signed with it. The signing engine registers one App ID per app and app
// extension: the main one is the app identifier (see appleIDAppIdentifier),
// and each extension identifier extends it past a '.'. An App ID therefore
// belongs to the app whose identifier is the longest one equal to it or
// prefixing it. Records of the same app on several devices share its App IDs.
func attributeAppIDs(list *model.AccountAppIDs, apps []model.InstalledApp, email string) {
	var owned []model.InstalledApp
	var identifiers []string
	for _, app := range apps {
		if app.IsExternalSigning() || !strings.EqualFold(app.Account, email) {
			continue
		}
		identifier := appleIDAppIdentifier(app, list.TeamID)
		if identifier == "" {
			continue
		}
		owned = append(owned, app)
		identifiers = append(identifiers, identifier)
	}

	counts := make(map[string]int)
	for i := range list.AppIDs {
		appID := &list.AppIDs[i]
		owner := ""
		for _, identifier := range identifiers {
			if (appID.Identifier == identifier || strings.HasPrefix(appID.Identifier, identifier+".")) && len(identifier) > len(owner) {
				owner = identifier
			}
		}
		if owner == "" {
			continue
		}
		counts[owner]++
		for j, app := range owned {
			if identifiers[j] == owner {
				appID.InstalledAppIDs = append(appID.InstalledAppIDs, app.ID)
			}
		}
	}

	list.Apps = make([]model.AccountAppIDUsage, 0, len(owned))
	for i, app := range owned {
		list.Apps = append(list.Apps, model.AccountAppIDUsage{
			InstalledAppID: app.ID,
			Name:           app.DisplayName(),
			Device:         app.Device,
			Count:          counts[identifiers[i]],
		})
	}
}

// invalidBundleIdentifierChars matches what the signing engine strips from a
// bundle identifier before it registers the App ID.
var invalidBundleIdentifierChars = regexp.MustCompile(`[^a-zA-Z0-9.-]`)

// appleIDAppIdentifier returns the main App ID identifier the signing engine
// registers for an Apple ID installation: the custom identifier when set,
// else the bundle identifier of the IPA, cleaned, followed by the team ID.
func appleIDAppIdentifier(app model.InstalledApp, teamID string) string {
	if app.CustomIdentifier != "" {
		return app.CustomIdentifier
	}
	if app.BundleIdentifier == "" || teamID == "" {
		return ""
	}
	return invalidBundleIdentifierChars.ReplaceAllString(app.BundleIdentifier, "") + "." + teamID
}

package model

// AccountAppIDs is the App ID listing of an Apple account, as reported by
// `plumesign account app-ids --json`, with each App ID attributed to the
// installed app that registered it.
type AccountAppIDs struct {
	TeamID string `json:"team_id"`
	// MaxQuantity and AvailableQuantity are the App ID budget Apple keeps
	// for the account. Apple omits them when the account has no limit.
	MaxQuantity       *int           `json:"max_quantity"`
	AvailableQuantity *int           `json:"available_quantity"`
	AppIDs            []AccountAppID `json:"app_ids"`
	// Apps lists the installed apps signed with the account and how many of
	// its App IDs each one uses.
	Apps []AccountAppIDUsage `json:"apps"`
}

// AccountAppID is one App ID registered in the team of an Apple account.
type AccountAppID struct {
	ID             string `json:"id"`
	Identifier     string `json:"identifier"`
	Name           string `json:"name"`
	Platform       string `json:"platform"`
	Wildcard       bool   `json:"wildcard"`
	ExpirationDate string `json:"expiration_date"`
	// InstalledAppIDs are the installed apps the App ID belongs to: one app
	// installed on several devices shares its App IDs. Empty when the App ID
	// was registered by another app or tool.
	InstalledAppIDs []uint `json:"installed_app_ids,omitempty"`
}

// AccountAppIDUsage is the number of App IDs an installed app uses.
type AccountAppIDUsage struct {
	InstalledAppID uint   `json:"installed_app_id"`
	Name           string `json:"name"`
	Device         string `json:"device"`
	Count          int    `json:"count"`
}

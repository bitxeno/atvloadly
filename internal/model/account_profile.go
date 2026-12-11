package model

// AccountProfile holds what the user set for an Apple ID account, such as its
// nickname. The signing engine owns the account list, so the profile is kept
// here. It is keyed by a UUIDv5 of the lowercase account email, so the email
// itself is not stored.
type AccountProfile struct {
	ID       string `gorm:"primarykey" json:"id"`
	Nickname string `json:"nickname"`
}

// TableName returns the name of the account profile table.
func (AccountProfile) TableName() string { return "account_profile" }

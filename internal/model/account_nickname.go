package model

// AccountNickname is a label the user gave an Apple ID account, shown next to
// its email wherever accounts are listed or selected. The signing engine owns
// the account list, so the label is kept here, keyed by the account email.
type AccountNickname struct {
	Email    string `gorm:"primarykey" json:"email"`
	Nickname string `json:"nickname"`
}

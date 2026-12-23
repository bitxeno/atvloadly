package manager

import "testing"

// An expired Apple session (Developer API error 1100) needs a new login, so
// it must be reported as an invalid account instead of being retried.
func TestAccountInvalid(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   bool
	}{
		{"session expired", "Error: Developer API error 1100 (HTTP Some(200)): Your session has expired. Please log in. [URL: https://developerservices2.apple.com/services/QH65B2/listTeams.action]", true},
		{"session creation failed", "DeveloperSession creation failed", true},
		{"device error", "Error: AFC_E_MUX_ERROR", false},
		{"other developer API error", "Error: Developer API error 7460 (HTTP Some(200)): You already have a current iOS Development certificate", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := accountInvalid(tt.output); got != tt.want {
				t.Fatalf("accountInvalid = %v, want %v", got, tt.want)
			}
		})
	}
}

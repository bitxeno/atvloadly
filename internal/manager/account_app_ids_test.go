package manager

import "testing"

// The JSON is the output of `plumesign account app-ids --json`. Fields Apple
// leaves out are null there.
func TestParseAccountAppIDs(t *testing.T) {
	output := []byte(`{
  "team_id": "TEAM123456",
  "max_quantity": 10,
  "available_quantity": 7,
  "app_ids": [
    {
      "id": "ABCDE12345",
      "identifier": "com.example.app.TEAM123456",
      "name": "Example",
      "platform": "ios",
      "wildcard": false,
      "expiration_date": "2026-12-15T10:00:00Z"
    },
    {
      "id": "FGHIJ67890",
      "identifier": "com.example.app.TEAM123456.widget",
      "name": null,
      "platform": null,
      "wildcard": false,
      "expiration_date": null
    }
  ]
}`)

	got, err := parseAccountAppIDs(output)
	if err != nil {
		t.Fatalf("parseAccountAppIDs() error = %v", err)
	}
	if got.TeamID != "TEAM123456" {
		t.Errorf("TeamID = %q", got.TeamID)
	}
	if got.MaxQuantity == nil || *got.MaxQuantity != 10 || got.AvailableQuantity == nil || *got.AvailableQuantity != 7 {
		t.Errorf("budget = %v / %v, want 7 of 10", got.AvailableQuantity, got.MaxQuantity)
	}
	if len(got.AppIDs) != 2 {
		t.Fatalf("AppIDs = %d, want 2", len(got.AppIDs))
	}
	if first := got.AppIDs[0]; first.ID != "ABCDE12345" || first.Identifier != "com.example.app.TEAM123456" || first.Name != "Example" || first.ExpirationDate != "2026-12-15T10:00:00Z" {
		t.Errorf("first App ID = %+v", first)
	}
	if second := got.AppIDs[1]; second.Name != "" || second.ExpirationDate != "" {
		t.Errorf("null fields must read as empty, got %+v", second)
	}
}

// Apple omits the budget for accounts without an App ID limit.
func TestParseAccountAppIDsWithoutBudget(t *testing.T) {
	got, err := parseAccountAppIDs([]byte(`{"team_id":"T","max_quantity":null,"available_quantity":null,"app_ids":[]}`))
	if err != nil {
		t.Fatalf("parseAccountAppIDs() error = %v", err)
	}
	if got.MaxQuantity != nil || got.AvailableQuantity != nil {
		t.Errorf("budget = %v / %v, want none", got.AvailableQuantity, got.MaxQuantity)
	}
	if got.AppIDs == nil {
		t.Error("AppIDs must be an empty list, not null")
	}
}

func TestParseAccountAppIDsRejectsInvalidOutput(t *testing.T) {
	if _, err := parseAccountAppIDs([]byte("not json")); err == nil {
		t.Fatal("parseAccountAppIDs() accepted invalid output")
	}
}

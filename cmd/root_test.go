package cmd

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestYavinURL(t *testing.T) {
	tests := []struct {
		environment string
		want        string
		wantErr     bool
	}{
		{"test", "https://uwconnecttest.uw.edu/api/unowr/v1/yavin", false},
		{"prod", "https://uwconnect.uw.edu/api/unowr/v1/yavin", false},
		{"production", "", true},
		{"", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.environment, func(t *testing.T) {
			got, err := yavinURL(tt.environment)
			if (err != nil) != tt.wantErr {
				t.Fatalf("yavinURL(%q) error = %v, wantErr %v", tt.environment, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("yavinURL(%q) = %q, want %q", tt.environment, got, tt.want)
			}
		})
	}
}

func TestRequestPayloadJSON(t *testing.T) {
	payload, err := newRequestPayload("REQ123", "hyak", "open")
	if err != nil {
		t.Fatal(err)
	}
	payload.WorkNotes = "notes"
	payload.AssignedTo = "user"
	payload.CommentWatch = "watch@example.com"
	payload.NoteWatch = "notes@example.com"
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]interface{}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{
		"type": "REQ", "recordNumber": "REQ123",
		"configurationItem": "High Performance Computing (Hyak)",
		"state":             float64(2),
		"workNotes":         "notes", "assignedTo": "user",
		"watchList": "watch@example.com", "workNotesList": "notes@example.com",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("payload = %s, want %#v", data, want)
	}
}

func TestRequestPayloadValidation(t *testing.T) {
	tests := []struct {
		record, ci, state string
		wantState         int
		wantErr           bool
	}{
		{"REQ123", "hyak", "o", 2, false},
		{"REQ123", "hyak", "open", 2, false},
		{"REQ123", "hyak", "r", 6, false},
		{"REQ123", "hyak", "resolve", 6, false},
		{"REQ123", "hyak", "resolved", 6, false},
		{"INC123", "hyak", "open", 0, true},
		{"REQ", "hyak", "open", 0, true},
		{"", "hyak", "open", 0, true},
		{"REQ123", "unknown", "open", 0, true},
		{"REQ123", "hyak", "unknown", 0, true},
	}
	for _, tt := range tests {
		payload, err := newRequestPayload(tt.record, tt.ci, tt.state)
		if (err != nil) != tt.wantErr {
			t.Errorf("newRequestPayload(%q, %q, %q) error = %v", tt.record, tt.ci, tt.state, err)
		} else if err == nil && payload.State != tt.wantState {
			t.Errorf("state for %q = %d, want %d", tt.state, payload.State, tt.wantState)
		}
	}
}

func TestRequestPayloadOmitsEmptyOptionalFields(t *testing.T) {
	payload, err := newRequestPayload("REQ123", "hyak", "open")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"REQ","recordNumber":"REQ123","configurationItem":"High Performance Computing (Hyak)","state":2}`
	if string(data) != want {
		t.Errorf("payload = %s, want %s", data, want)
	}
}

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/spf13/viper"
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

func TestCheckYavinResponse(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantErrors []string
	}{
		{
			name: "success", status: 200,
			body: `{"result":{"statusCode":"200","message":{"Record":{"Number":"REQ123"}},"details":null}}`,
		},
		{
			name: "application error", status: 200,
			body:       `{"result":{"statusCode":"400","message":"Parameter(s) missing or invalid","details":"{\"MissingParameters\":[\"shortDesc\"]}"}}`,
			wantErrors: []string{`400`, `Parameter(s) missing or invalid`, `{"MissingParameters":["shortDesc"]}`},
		},
		{
			name: "HTTP error with Yavin details", status: 400,
			body:       `{"result":{"statusCode":"400","message":"Invalid request","details":{"field":"state"}}}`,
			wantErrors: []string{`400 Bad Request`, `Invalid request`, `{"field":"state"}`},
		},
		{
			name: "HTTP error with success result", status: 500,
			body:       `{"result":{"statusCode":"200"}}`,
			wantErrors: []string{`500 Internal Server Error`},
		},
		{
			name: "HTTP error with non-JSON body", status: 401,
			body: "Unauthorized", wantErrors: []string{"401 Unauthorized", "Unauthorized"},
		},
		{name: "invalid JSON", status: 200, body: `{`, wantErrors: []string{"invalid Yavin response JSON"}},
		{name: "missing result", status: 200, body: `{}`, wantErrors: []string{"missing result.statusCode"}},
		{name: "null result", status: 200, body: `{"result":null}`, wantErrors: []string{"missing result.statusCode"}},
		{name: "missing status", status: 200, body: `{"result":{}}`, wantErrors: []string{"missing result.statusCode"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := &http.Response{
				StatusCode: tt.status,
				Status:     http.StatusText(tt.status),
				Body:       io.NopCloser(strings.NewReader(tt.body)),
			}
			resp.Status = fmt.Sprintf("%d %s", tt.status, resp.Status)
			err := checkYavinResponse(resp)
			if len(tt.wantErrors) == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected an error")
			}
			for _, want := range tt.wantErrors {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

func TestCheckYavinResponseReadError(t *testing.T) {
	resp := &http.Response{
		Status: "200 OK",
		Body:   io.NopCloser(iotest.ErrReader(errors.New("read failed"))),
	}
	if err := checkYavinResponse(resp); err == nil || !strings.Contains(err.Error(), "read failed") {
		t.Errorf("expected response read error, got %v", err)
	}
}

func TestValidateWorkNotes(t *testing.T) {
	tests := []struct {
		name    string
		notes   string
		wantErr bool
	}{
		{"empty", "", false},
		{"at limit", strings.Repeat("x", 8000), false},
		{"over limit", strings.Repeat("x", 8001), true},
		{"multibyte at limit", strings.Repeat("\u00e9", 8000), false},
		{"multibyte over limit", strings.Repeat("\u00e9", 8001), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateWorkNotes(tt.notes)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateWorkNotes() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil && (!strings.Contains(err.Error(), "8001") || !strings.Contains(err.Error(), "record was not updated")) {
				t.Errorf("error lacks length or update status: %v", err)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestOversizedWorkNotesAreNotSent(t *testing.T) {
	oldEnvironment, oldRecord, oldCI, oldState := environment, RecordNumber, CI, state
	oldUsername, oldPassword := viper.Get("SNAPI_USERNAME"), viper.Get("SNAPI_PASSWORD")
	oldTransport := http.DefaultTransport
	t.Cleanup(func() {
		environment, RecordNumber, CI, state = oldEnvironment, oldRecord, oldCI, oldState
		viper.Set("SNAPI_USERNAME", oldUsername)
		viper.Set("SNAPI_PASSWORD", oldPassword)
		http.DefaultTransport = oldTransport
	})
	environment, RecordNumber, CI, state = "test", "REQ123", "hyak", "open"
	viper.Set("SNAPI_USERNAME", "user")
	viper.Set("SNAPI_PASSWORD", "password")
	sent := false
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		sent = true
		return nil, errors.New("unexpected request")
	})

	err := rootCmd.RunE(rootCmd, []string{"true", strings.Repeat("x", 8001)})
	if err == nil || !strings.Contains(err.Error(), "command already ran, record was not updated") {
		t.Fatalf("expected work-note limit error, got %v", err)
	}
	if sent {
		t.Error("oversized work notes were sent")
	}
}

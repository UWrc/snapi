package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/spf13/viper"
)

func TestVersionFlags(t *testing.T) {
	oldOut := rootCmd.OutOrStdout()
	t.Cleanup(func() {
		rootCmd.SetOut(oldOut)
		rootCmd.SetArgs(nil)
	})

	for _, arg := range []string{"-v", "--version"} {
		t.Run(arg, func(t *testing.T) {
			var output bytes.Buffer
			rootCmd.SetOut(&output)
			rootCmd.SetArgs([]string{arg})
			if err := rootCmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if got, want := output.String(), version+"\n"; got != want {
				t.Errorf("output = %q, want %q", got, want)
			}
			flag := rootCmd.Flags().Lookup("version")
			if err := flag.Value.Set("false"); err != nil {
				t.Fatal(err)
			}
			flag.Changed = false
		})
	}
}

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

func TestRequestPayloadStringState(t *testing.T) {
	for _, state := range []int{2, 6} {
		payload := Payload{Type: "REQ", RecordNumber: "REQ123", State: state}
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Type         string `json:"type"`
			RecordNumber string `json:"recordNumber"`
			State        string `json:"state"`
		}
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if got.Type != payload.Type || got.RecordNumber != payload.RecordNumber ||
			(state == 2 && got.State != "2") || (state == 6 && got.State != "6") {
			t.Errorf("unexpected payload for state %d: %s", state, data)
		}
	}
}

func TestRequestPayloadJSON(t *testing.T) {
	payload, err := newRequestPayload("REQ123", "hyak", "open")
	if err != nil {
		t.Fatal(err)
	}
	payload.WorkNotes = "notes"
	payload.AssignedTo = "user"
	payload.CloseCode = "sample-code"
	payload.Comments = "Sample public comment"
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
		"state":             "2",
		"workNotes":         "notes", "assignedTo": "user",
		"closeCode": "sample-code", "comments": "Sample public comment",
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
	want := `{"type":"REQ","recordNumber":"REQ123","configurationItem":"High Performance Computing (Hyak)","state":"2"}`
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
			err := checkYavinResponse(resp, nil)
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
	if err := checkYavinResponse(resp, nil); err == nil || !strings.Contains(err.Error(), "read failed") {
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

func TestResponseLogging(t *testing.T) {
	tests := []struct {
		status  int
		body    string
		wantErr bool
	}{
		{200, `{"result":{"statusCode":"200"}}`, false},
		{400, `{"result":{"statusCode":"400","message":"bad request"}}`, true},
	}
	for _, tt := range tests {
		var log bytes.Buffer
		resp := &http.Response{
			StatusCode: tt.status,
			Status:     fmt.Sprintf("%d %s", tt.status, http.StatusText(tt.status)),
			Body:       io.NopCloser(strings.NewReader(tt.body)),
		}
		err := checkYavinResponse(resp, &log)
		if (err != nil) != tt.wantErr {
			t.Fatalf("status %d: error = %v, wantErr %v", tt.status, err, tt.wantErr)
		}
		if want := "HTTP " + resp.Status + "\n\n" + tt.body; log.String() != want {
			t.Errorf("log = %q, want %q", log.String(), want)
		}
	}
}

type errorWriter struct{}

func (errorWriter) Write([]byte) (int, error) {
	return 0, errors.New("disk full")
}

func TestResponseLogWriteError(t *testing.T) {
	resp := &http.Response{
		StatusCode: 200,
		Status:     "200 OK",
		Body:       io.NopCloser(strings.NewReader(`{"result":{"statusCode":"200"}}`)),
	}
	err := checkYavinResponse(resp, errorWriter{})
	if err == nil || !strings.Contains(err.Error(), "write Yavin response log: disk full") {
		t.Fatalf("expected log write error, got %v", err)
	}
}

func TestResponseLogDirectory(t *testing.T) {
	oldEnvironment, oldRecord, oldCI, oldState, oldDir := environment, RecordNumber, CI, state, responseLogDir
	oldUsername, oldPassword := viper.Get("SNAPI_USERNAME"), viper.Get("SNAPI_PASSWORD")
	oldTransport := http.DefaultTransport
	t.Cleanup(func() {
		environment, RecordNumber, CI, state, responseLogDir = oldEnvironment, oldRecord, oldCI, oldState, oldDir
		viper.Set("SNAPI_USERNAME", oldUsername)
		viper.Set("SNAPI_PASSWORD", oldPassword)
		http.DefaultTransport = oldTransport
	})
	environment, RecordNumber, CI, state = "test", "REQ123", "hyak", "open"
	viper.Set("SNAPI_USERNAME", "user")
	viper.Set("SNAPI_PASSWORD", "password")
	responseLogDir = filepath.Join(t.TempDir(), "logs")
	const body = `{"result":{"statusCode":"200","message":{"Record":{"Number":"REQ123"}}}}`
	sent := 0
	var requests []string
	oldArgs := os.Args
	t.Cleanup(func() { os.Args = oldArgs })
	os.Args = []string{"snapi", "--env", "test", "-r", "REQ123", "--response-log-dir", responseLogDir}
	command, err := json.Marshal(os.Args)
	if err != nil {
		t.Fatal(err)
	}
	http.DefaultTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		sent++
		var payload Payload
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatal(err)
		}
		requests = append(requests, string(raw))
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if payload.WorkNotes != "" {
			t.Errorf("unexpected work notes without a wrapped command: %q", payload.WorkNotes)
		}
		return &http.Response{
			StatusCode: 200, Status: "200 OK",
			Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header),
		}, nil
	})

	for i := 0; i < 2; i++ {
		if err := rootCmd.RunE(rootCmd, nil); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(responseLogDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || sent != 2 {
		t.Fatalf("got %d logs and %d requests, want 1 log and 2 requests", len(entries), sent)
	}
	for _, entry := range entries {
		path := filepath.Join(responseLogDir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0077 != 0 {
			t.Errorf("log %s is accessible to other users: %v", path, info.Mode())
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		records := strings.Split(strings.TrimSuffix(string(data), "\n\n"), "\n\nTimestamp: ")
		if len(records) != 2 {
			t.Fatalf("expected two entries, got %d", len(records))
		}
		for i, record := range records {
			timestamp, contents, _ := strings.Cut(strings.TrimPrefix(record, "Timestamp: "), "\n")
			when, err := time.Parse(time.RFC3339Nano, timestamp)
			if err != nil || entry.Name() != "yavin-response-"+when.Format(time.DateOnly)+".log" {
				t.Fatalf("timestamp %q does not match daily log %s: %v", timestamp, entry.Name(), err)
			}
			want := "Command: " + string(command) + "\nRequest JSON: " + requests[i] + "\nHTTP 200 OK\n\n" + body
			if contents != want {
				t.Errorf("unexpected log entry: %s", contents)
			}
		}
	}

	responseLogDir = filepath.Join(responseLogDir, entries[0].Name(), "invalid")
	if err := rootCmd.RunE(rootCmd, nil); err == nil || !strings.Contains(err.Error(), "request not sent") {
		t.Fatalf("expected directory error, got %v", err)
	}
	if sent != 2 {
		t.Errorf("request sent despite log creation failure")
	}
}

func TestGetWorkNotesFormat(t *testing.T) {
	var stdout, stderr bytes.Buffer
	notes, err := GetWorkNotes(
		[]string{"sh", "-c", `printf 'first\nsecond\n'; printf 'problem' >&2`},
		strings.NewReader(""), &stdout, &stderr,
	)
	if err != nil {
		t.Fatalf("GetWorkNotes() error = %v", err)
	}
	for _, part := range []string{
		"[code]Ran on <code>",
		"<b>Command: <code>sh -c ",
		"<code>--- STDOUT ---</code><br /><br /><pre>first<br />second<br /></pre>",
		"<code>--- STDERR ---</code><br /><br /><pre>problem</pre>[/code]",
	} {
		if !strings.Contains(notes, part) {
			t.Errorf("work notes %q do not contain %q", notes, part)
		}
	}
	if stdout.String() != "first\nsecond\n" || stderr.String() != "problem" {
		t.Errorf("live output = stdout %q, stderr %q", stdout.String(), stderr.String())
	}
}

func TestGetWorkNotesEscapesCommandOutput(t *testing.T) {
	notes, err := GetWorkNotes(
		[]string{"printf", "%s", `</pre>[/code]<b>&`},
		strings.NewReader(""), io.Discard, io.Discard,
	)
	if err != nil {
		t.Fatalf("GetWorkNotes() error = %v", err)
	}
	if !strings.Contains(notes, "<pre>&lt;/pre&gt;&#91;/code]&lt;b&gt;&amp;</pre>") {
		t.Errorf("work notes did not escape command output: %q", notes)
	}
	if strings.Count(notes, "[/code]") != 1 || !strings.HasSuffix(notes, "[/code]") {
		t.Errorf("work notes contain an unexpected closing code marker: %q", notes)
	}
}

func TestGetWorkNotesForwardsInputWithoutCapturingIt(t *testing.T) {
	const privateInput = "private response"
	var stdout, stderr bytes.Buffer
	notes, err := GetWorkNotes(
		[]string{"sh", "-c", `read -r answer; if [ -n "$answer" ]; then printf 'accepted\n'; fi; printf 'warning\n' >&2`},
		strings.NewReader(privateInput+"\n"), &stdout, &stderr,
	)
	if err != nil {
		t.Fatalf("GetWorkNotes() error = %v", err)
	}
	if stdout.String() != "accepted\n" || stderr.String() != "warning\n" {
		t.Errorf("live output = stdout %q, stderr %q", stdout.String(), stderr.String())
	}
	for _, output := range []string{notes, stdout.String(), stderr.String()} {
		if strings.Contains(output, privateInput) {
			t.Errorf("interactive input was exposed in output %q", output)
		}
	}
	if !strings.Contains(notes, "<pre>accepted<br /></pre>") ||
		!strings.Contains(notes, "<pre>warning<br /></pre>") {
		t.Errorf("captured output missing from work notes: %q", notes)
	}
}

func TestGetWorkNotesReportsChildFailures(t *testing.T) {
	tests := []struct {
		name    string
		command []string
		wantErr string
	}{
		{
			name:    "start failure",
			command: []string{filepath.Join(t.TempDir(), "missing-command")},
			wantErr: "start wrapped command",
		},
		{
			name:    "nonzero exit",
			command: []string{"sh", "-c", `printf 'partial output\n'; exit 7`},
			wantErr: "wrapped command exited with status 7",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			notes, err := GetWorkNotes(tt.command, strings.NewReader(""), &stdout, &stderr)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("GetWorkNotes() error = %v, want %q", err, tt.wantErr)
			}
			if tt.name == "nonzero exit" && (!strings.Contains(notes, "partial output") || stdout.String() != "partial output\n") {
				t.Errorf("output was not preserved on child failure: notes %q, stdout %q", notes, stdout.String())
			}
		})
	}
}

type workNotesCommandTest struct {
	payloads []Payload
	stdout   bytes.Buffer
	stderr   bytes.Buffer
}

func setupWorkNotesCommandTest(t *testing.T, responseBody string) *workNotesCommandTest {
	t.Helper()
	oldEnvironment, oldRecord, oldCI, oldState, oldLogDir := environment, RecordNumber, CI, state, responseLogDir
	oldUsername, oldPassword := viper.Get("SNAPI_USERNAME"), viper.Get("SNAPI_PASSWORD")
	oldTransport := http.DefaultTransport
	oldIn, oldOut, oldErr := rootCmd.InOrStdin(), rootCmd.OutOrStdout(), rootCmd.ErrOrStderr()
	t.Cleanup(func() {
		environment, RecordNumber, CI, state, responseLogDir = oldEnvironment, oldRecord, oldCI, oldState, oldLogDir
		viper.Set("SNAPI_USERNAME", oldUsername)
		viper.Set("SNAPI_PASSWORD", oldPassword)
		http.DefaultTransport = oldTransport
		rootCmd.SetIn(oldIn)
		rootCmd.SetOut(oldOut)
		rootCmd.SetErr(oldErr)
	})

	environment, RecordNumber, CI, state = "test", "REQ123", "hyak", "open"
	responseLogDir = ""
	viper.Set("SNAPI_USERNAME", "user")
	viper.Set("SNAPI_PASSWORD", "password")
	test := &workNotesCommandTest{}
	rootCmd.SetIn(strings.NewReader(""))
	rootCmd.SetOut(&test.stdout)
	rootCmd.SetErr(&test.stderr)
	http.DefaultTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		var payload Payload
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		test.payloads = append(test.payloads, payload)
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Body:       io.NopCloser(strings.NewReader(responseBody)),
			Header:     make(http.Header),
		}, nil
	})
	return test
}

func TestChildFailureDoesNotPreventTicketUpdate(t *testing.T) {
	test := setupWorkNotesCommandTest(t, `{"result":{"statusCode":"200"}}`)
	err := rootCmd.RunE(rootCmd, []string{"sh", "-c", `printf 'partial output\n'; exit 7`})
	if err == nil || !strings.Contains(err.Error(), "wrapped command exited with status 7") {
		t.Fatalf("RunE() error = %v, want child exit failure", err)
	}
	if len(test.payloads) != 1 {
		t.Fatalf("got %d ticket requests, want 1", len(test.payloads))
	}
	if !strings.Contains(test.payloads[0].WorkNotes, "partial output") {
		t.Errorf("ticket work notes omitted child output: %q", test.payloads[0].WorkNotes)
	}
	if !strings.Contains(test.stdout.String(), "partial output") ||
		!strings.Contains(test.stdout.String(), "Yavin reported success") {
		t.Errorf("live output did not include child and ticket output: %q", test.stdout.String())
	}
}

func TestChildAndTicketFailuresAreBothReported(t *testing.T) {
	test := setupWorkNotesCommandTest(t, `{"result":{"statusCode":"400","message":"ticket update failed"}}`)
	err := rootCmd.RunE(rootCmd, []string{"sh", "-c", `printf 'partial output\n'; exit 7`})
	if err == nil {
		t.Fatal("RunE() returned nil, want child and ticket failures")
	}
	for _, want := range []string{"wrapped command exited with status 7", "Yavin status \"400\"", "ticket update failed"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("RunE() error %q does not contain %q", err, want)
		}
	}
	if len(test.payloads) != 1 {
		t.Fatalf("got %d ticket requests, want 1", len(test.payloads))
	}
}

package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var version string = "0.0.3"
var environment string
var KeyFile string
var RecordNumber string
var CI string
var state string
var AssignedTo string
var CommentWatch string
var NoteWatch string
var responseLogDir string

type Payload struct {
	Type         string `json:"type"`
	RecordNumber string `json:"recordNumber"`
	CI           string `json:"configurationItem"`
	State        int    `json:"state"`
	WorkNotes    string `json:"workNotes,omitempty"`
	AssignedTo   string `json:"assignedTo,omitempty"`
	CommentWatch string `json:"watchList,omitempty"`
	NoteWatch    string `json:"workNotesList,omitempty"`
}

func validateWorkNotes(notes string) error {
	const maxWorkNotesLength = 8000
	if length := utf8.RuneCountInString(notes); length > maxWorkNotesLength {
		return fmt.Errorf("generated work notes contain %d characters (maximum %d); command already ran, record was not updated", length, maxWorkNotesLength)
	}
	return nil
}

func newRequestPayload(recordNumber, ci, state string) (Payload, error) {
	if !strings.HasPrefix(recordNumber, "REQ") || len(recordNumber) == len("REQ") {
		return Payload{}, fmt.Errorf("record must be a REQ record number")
	}

	cis := map[string]string{
		"hyak":     "High Performance Computing (Hyak)",
		"tillicum": "Tillicum",
		"kopah":    "Kopah",
		"lolo":     "Shared Central File System (lolo)",
	}
	configurationItem, ok := cis[ci]
	if !ok {
		return Payload{}, fmt.Errorf("invalid configuration item %q", ci)
	}

	states := map[string]int{
		"o": 2, "open": 2,
		"r": 6, "resolve": 6, "resolved": 6,
	}
	stateValue, ok := states[state]
	if !ok {
		return Payload{}, fmt.Errorf("invalid state %q: use open or resolved", state)
	}

	return Payload{
		Type:         "REQ",
		RecordNumber: recordNumber,
		CI:           configurationItem,
		State:        stateValue,
	}, nil
}

func yavinURL(environment string) (string, error) {
	switch environment {
	case "test":
		return "https://uwconnecttest.uw.edu/api/unowr/v1/yavin", nil
	case "prod":
		return "https://uwconnect.uw.edu/api/unowr/v1/yavin", nil
	default:
		return "", fmt.Errorf("invalid environment %q: use test or prod", environment)
	}
}

type yavinResult struct {
	StatusCode string          `json:"statusCode"`
	Message    json.RawMessage `json:"message"`
	Details    json.RawMessage `json:"details"`
}

func responseValue(value json.RawMessage) string {
	if len(value) == 0 || string(value) == "null" {
		return ""
	}
	var text string
	if err := json.Unmarshal(value, &text); err == nil {
		return text
	}
	return string(value)
}

func resultError(result *yavinResult) string {
	message := fmt.Sprintf("Yavin status %q", result.StatusCode)
	if value := responseValue(result.Message); value != "" {
		message += ": " + value
	}
	if value := responseValue(result.Details); value != "" {
		message += "; details: " + value
	}
	return message
}

func checkYavinResponse(resp *http.Response, responseLog io.Writer) error {
	body, readErr := io.ReadAll(resp.Body)
	var logErr error
	if responseLog != nil {
		if _, err := fmt.Fprintf(responseLog, "HTTP %s\n\n%s", resp.Status, body); err != nil {
			logErr = fmt.Errorf("write Yavin response log: %w (record update may have occurred)", err)
		}
	}
	if readErr != nil {
		readErr = fmt.Errorf("read Yavin response (HTTP %s): %w", resp.Status, readErr)
	}
	if readErr != nil || logErr != nil {
		return errors.Join(readErr, logErr)
	}
	var envelope struct {
		Result *yavinResult `json:"result"`
	}
	decodeErr := json.Unmarshal(body, &envelope)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if decodeErr == nil && envelope.Result != nil {
			return fmt.Errorf("Yavin HTTP %s: %s", resp.Status, resultError(envelope.Result))
		}
		return fmt.Errorf("Yavin HTTP %s: %s", resp.Status, body)
	}
	if decodeErr != nil {
		return fmt.Errorf("invalid Yavin response JSON: %w", decodeErr)
	}
	if envelope.Result == nil || envelope.Result.StatusCode == "" {
		return fmt.Errorf("invalid Yavin response: missing result.statusCode")
	}
	if envelope.Result.StatusCode != "200" {
		return fmt.Errorf("%s", resultError(envelope.Result))
	}
	return nil
}

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:   "snapi [flags] [command]",
	Short: fmt.Sprintf("snapi v%s: A command line tool to interact with the ServiceNow API.", version),
	Long:  ``,
	Args:  cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) (runErr error) {
		url, err := yavinURL(environment)
		if err != nil {
			return err
		}
		data, err := newRequestPayload(RecordNumber, CI, state)
		if err != nil {
			return err
		}

		// Read in API credentials.
		username := viper.Get("SNAPI_USERNAME").(string)
		password := viper.Get("SNAPI_PASSWORD").(string)

		WorkNotes := ""
		if len(args) > 0 {
			WorkNotes = GetWorkNotes(args)
		}
		if err := validateWorkNotes(WorkNotes); err != nil {
			return err
		}

		data.WorkNotes = WorkNotes
		data.AssignedTo = AssignedTo
		data.CommentWatch = CommentWatch
		data.NoteWatch = NoteWatch
		payloadBytes, err := json.Marshal(data)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		req, err := http.NewRequest("POST", url, bytes.NewBuffer(payloadBytes))
		if err != nil {
			return fmt.Errorf("create request: %w", err)
		}

		req.Header.Set("Content-Type", "application/json")
		req.SetBasicAuth(username, password)

		var responseLog *os.File
		if responseLogDir != "" {
			if err := os.MkdirAll(responseLogDir, 0700); err != nil {
				return fmt.Errorf("create response log directory (request not sent; command may already have run): %w", err)
			}
			responseLog, err = os.CreateTemp(responseLogDir, "yavin-response-*.log")
			if err != nil {
				return fmt.Errorf("create response log (request not sent; command may already have run): %w", err)
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Response log: %s\n", responseLog.Name())
			defer func() {
				if err := responseLog.Close(); err != nil {
					runErr = errors.Join(runErr, fmt.Errorf("close response log %s: %w", responseLog.Name(), err))
				}
			}()
		}

		// Send the API call
		client := &http.Client{}
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("send Yavin request: %w", err)
		}
		defer resp.Body.Close()

		var logWriter io.Writer
		if responseLog != nil {
			logWriter = responseLog
		}
		if err := checkYavinResponse(resp, logWriter); err != nil {
			return err
		}
		stateName := "OPEN"
		if data.State == 6 {
			stateName = "RESOLVED"
		}
		fmt.Printf("%s updated [%s].\n", RecordNumber, stateName)
		return nil
	},
}

// Execute adds all child commands to the root command and sets flags appropriately.
func Execute() {
	rootCmd.Flags().SetInterspersed(false)
	err := rootCmd.Execute()
	if err != nil {
		os.Exit(1)
	}
}

func init() {
	// This function runs before main() and sets up the application.
	cobra.OnInitialize(GetCredentials)

	rootCmd.PersistentFlags().StringVarP(&KeyFile, "key", "k", "", "API key file.")
	rootCmd.PersistentFlags().StringVar(&environment, "environment", "prod", "Yavin environment: test or prod.")
	rootCmd.PersistentFlags().StringVar(&responseLogDir, "response-log-dir", "", "Write API responses to private files in this directory.")
	rootCmd.PersistentFlags().StringVarP(&CI, "configuration-item", "c", "hyak", "Configuration item (required).")
	rootCmd.PersistentFlags().StringVarP(&AssignedTo, "assigned-to", "a", "", "A single netID or email address for the primary contact working on the record.")
	rootCmd.PersistentFlags().StringVarP(&CommentWatch, "watch-list", "w", "", "A comma-separated list of email addresses to add to the watch list for this record. This is for all customer facing communications.")
	rootCmd.PersistentFlags().StringVarP(&NoteWatch, "note-list", "n", "", "A comma-separated list of email addresses to add to the work note watch list for this record. This is for all internal (i.e., non-customer) facing communications and notes.")
	rootCmd.PersistentFlags().StringVarP(&state, "state", "s", "open", "The state of the record. Valid values are (o)pen or (r)esolved.")

	rootCmd.Flags().StringVarP(&RecordNumber, "record", "r", "", "Service Now REQ record number (required).")
	rootCmd.MarkFlagRequired("record")
}

func GetCredentials() {
	if KeyFile != "" {
		_, err := os.Stat(KeyFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading config file: %s\n", err)
			os.Exit(1)
		} else {
			viper.SetConfigFile(KeyFile)
		}
	} else {
		viper.AddConfigPath(".")
		home, _ := os.UserHomeDir()
		viper.AddConfigPath(home)
		viper.SetConfigName(".snapi")
	}
	viper.SetConfigType("dotenv")

	err := viper.ReadInConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error reading config file: %s\n", err)
		os.Exit(1)
	}
}

func workNotesText(s string) string {
	return strings.ReplaceAll(html.EscapeString(s), "[", "&#91;")
}

func GetWorkNotes(args []string) string {
	// Get context of command being run.
	user, _ := user.Current()
	hostname, _ := os.Hostname()
	cwd, _ := os.Getwd()

	// STDOUT buffer
	var stdoutBuf bytes.Buffer
	stdoutWriter := io.MultiWriter(os.Stdout, &stdoutBuf)

	// STDERR buffer
	var stderrBuf bytes.Buffer
	stderrWriter := io.MultiWriter(os.Stderr, &stderrBuf)

	// Run command and save output.
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout = stdoutWriter
	cmd.Stderr = stderrWriter
	cmd.Run()

	return fmt.Sprintf("[code]Ran on <code>%s</code> by <code>%s</code> in <code>%s</code>.<br /><br /><b>Command: <code>%s</code></b><br /><br /><code>--- STDOUT ---</code><br /><br /><pre>%s</pre><br /><br /><code>--- STDERR ---</code><br /><br /><pre>%s</pre>[/code]",
		workNotesText(hostname), workNotesText(user.Username), workNotesText(cwd), workNotesText(strings.Join(args, " ")),
		strings.ReplaceAll(workNotesText(stdoutBuf.String()), "\n", "<br />"),
		strings.ReplaceAll(workNotesText(stderrBuf.String()), "\n", "<br />"))
}

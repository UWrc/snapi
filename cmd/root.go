package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"golang.org/x/term"
)

var version string = "0.1.1"
var environment string
var KeyFile string
var RecordNumber string
var CI string
var state string
var AssignedTo string
var closeCode string
var comments string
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
	CloseCode    string `json:"closeCode,omitempty"`
	Comments     string `json:"comments,omitempty"`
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

	configurationItem := config.ConfigurationItems.Values[ci]
	if configurationItem == "" {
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
	Long: fmt.Sprintf(`snapi v%s: A command line tool to interact with the ServiceNow API.

Update an existing UW Connect request.

Configuration: ~/.snapi/config is JSON with "closeCodes" and
"configurationItems" sections. Each has a "default" key and a "values" object.
For close codes, map API values to display labels. For CIs, map CLI aliases
to UW Connect display names. For example:
  {"closeCodes":{"default":"Solved (Permanently)","values":{"Solved (Permanently)":"Complete"}},
   "configurationItems":{"default":"hyak","values":{"hyak":"High Performance Computing (Hyak)"}}}
The close-code default applies only to resolved updates.
Run snapi close-codes to list the numbers and values accepted by --close-code.
Numbers follow alphabetical value order and can change when values change.

Credentials: ~/.snapi/credentials (or --key) is a dotenv file with
SNAPI_USERNAME=<username> and SNAPI_PASSWORD=<password> on separate lines.
A legacy ~/.snapi file is migrated with a private ~/.snapi.backup copy.`, version),
	Args: cobra.ArbitraryArgs,
	PreRunE: func(cmd *cobra.Command, args []string) error {
		return GetCredentials()
	},
	RunE: func(cmd *cobra.Command, args []string) (runErr error) {
		var commandErr error
		defer func() {
			runErr = errors.Join(runErr, commandErr)
		}()

		url, err := yavinURL(environment)
		if err != nil {
			return err
		}
		data, err := newRequestPayload(RecordNumber, CI, state)
		if err != nil {
			return err
		}
		if cmd.Flags().Changed("close-code") || data.State == 6 {
			data.CloseCode, err = resolveCloseCode(config.CloseCodes.Values, closeCode)
			if err != nil {
				return err
			}
		}

		// Read in API credentials.
		username := viper.GetString("SNAPI_USERNAME")
		password := viper.GetString("SNAPI_PASSWORD")

		WorkNotes := ""
		if len(args) > 0 {
			WorkNotes, commandErr = GetWorkNotes(args, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
		}
		if err := validateWorkNotes(WorkNotes); err != nil {
			return err
		}

		data.WorkNotes = WorkNotes
		data.AssignedTo = AssignedTo
		data.Comments = comments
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
		var logEntry bytes.Buffer
		if responseLogDir != "" {
			if err := os.MkdirAll(responseLogDir, 0700); err != nil {
				return fmt.Errorf("create response log directory (request not sent; command may already have run): %w", err)
			}
			now := time.Now()
			logPath := filepath.Join(responseLogDir, "yavin-response-"+now.Format(time.DateOnly)+".log")
			responseLog, err = os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
			if err != nil {
				return fmt.Errorf("open response log (request not sent; command may already have run): %w", err)
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Response log: %s\n", responseLog.Name())
			defer func() {
				if err := responseLog.Close(); err != nil {
					runErr = errors.Join(runErr, fmt.Errorf("close response log %s: %w", responseLog.Name(), err))
				}
			}()
			info, err := responseLog.Stat()
			if err != nil {
				return fmt.Errorf("check response log (request not sent): %w", err)
			}
			if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
				return fmt.Errorf("response log %s must be a private regular file (request not sent)", logPath)
			}
			command, err := json.Marshal(os.Args)
			if err != nil {
				return fmt.Errorf("encode command for response log (request not sent): %w", err)
			}
			fmt.Fprintf(&logEntry, "Timestamp: %s\nCommand: %s\nRequest JSON: %s\n", now.Format(time.RFC3339Nano), command, payloadBytes)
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
			logWriter = &logEntry
		}
		err = checkYavinResponse(resp, logWriter)
		if responseLog != nil {
			logEntry.WriteString("\n\n")
			if _, writeErr := responseLog.Write(logEntry.Bytes()); writeErr != nil {
				err = errors.Join(err, fmt.Errorf("append response log (record update may have occurred): %w", writeErr))
			}
		}
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s: Yavin reported success (HTTP %s, Yavin status 200).\n", RecordNumber, resp.Status); err != nil {
			return err
		}
		if data.State == 6 {
			_, err := fmt.Fprintln(cmd.ErrOrStderr(), "Note: Due to a Yavin API bug, the ticket may need to be resolved manually.")
			return err
		}
		return nil
	},
}

// Execute adds all child commands to the root command and sets flags appropriately.
func Execute() {
	home, err := os.UserHomeDir()
	if err == nil {
		config, err = prepareConfig(home, config)
	}
	if err != nil {
		fmt.Fprintf(rootCmd.ErrOrStderr(), "Error loading snapi configuration: %v\n", err)
		os.Exit(1)
	}
	CI, closeCode = config.ConfigurationItems.Default, config.CloseCodes.Default
	rootCmd.PersistentFlags().Lookup("configuration-item").DefValue = CI
	rootCmd.PersistentFlags().Lookup("close-code").DefValue = closeCode
	rootCmd.Flags().SetInterspersed(false)
	err = rootCmd.Execute()
	if err != nil {
		os.Exit(1)
	}
}

func sortedCloseCodes(values map[string]string) []string {
	return slices.Sorted(maps.Keys(values))
}

func resolveCloseCode(values map[string]string, input string) (string, error) {
	if input == "" || values[input] != "" {
		return input, nil
	}
	if number, err := strconv.Atoi(input); err == nil && number > 0 && number <= len(values) {
		return sortedCloseCodes(values)[number-1], nil
	}
	return "", fmt.Errorf("unknown close code %q; run snapi close-codes to list configured values", input)
}

var closeCodesCmd = &cobra.Command{
	Use:   "close-codes",
	Short: "Print Yavin close-code IDs, values, and display labels",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		var output strings.Builder
		table := tabwriter.NewWriter(&output, 0, 0, 4, ' ', 0)
		if _, err := fmt.Fprintln(table, "ID\tValue\tLabel"); err != nil {
			return err
		}
		for i, value := range sortedCloseCodes(config.CloseCodes.Values) {
			if _, err := fmt.Fprintf(table, "%d\t%s\t%s\n", i+1, value, config.CloseCodes.Values[value]); err != nil {
				return err
			}
		}
		if err := table.Flush(); err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		text := output.String()
		if file, ok := out.(*os.File); ok && os.Getenv("NO_COLOR") == "" &&
			os.Getenv("TERM") != "dumb" && term.IsTerminal(int(file.Fd())) {
			header, rows, _ := strings.Cut(text, "\n")
			text = strings.NewReplacer("ID", "\x1b[1;36mID\x1b[0m", "Value", "\x1b[1;36mValue\x1b[0m",
				"Label", "\x1b[1;36mLabel\x1b[0m").Replace(header) + "\n" + rows
		}
		_, err := io.WriteString(out, text)
		return err
	},
}

func init() {
	rootCmd.CompletionOptions.DisableDefaultCmd = true
	rootCmd.AddCommand(closeCodesCmd)
	rootCmd.PersistentFlags().StringVarP(&KeyFile, "key", "k", "", "API key file.")
	rootCmd.PersistentFlags().StringVar(&environment, "environment", "prod", "Yavin environment: test or prod.")
	rootCmd.PersistentFlags().StringVar(&responseLogDir, "response-log-dir", "", "Append API requests and responses to a private daily log in this directory.")
	rootCmd.PersistentFlags().StringVarP(&CI, "configuration-item", "c", config.ConfigurationItems.Default, "Configuration item.")
	rootCmd.PersistentFlags().StringVarP(&AssignedTo, "assigned-to", "a", "", "A single netID or email address for the primary contact working on the record.")
	rootCmd.PersistentFlags().StringVar(&closeCode, "close-code", config.CloseCodes.Default, "Yavin close-code ID or exact value for resolving a request.")
	rootCmd.PersistentFlags().StringVar(&comments, "comments", "", "Comment visible to everyone on the ticket.")
	rootCmd.PersistentFlags().StringVarP(&CommentWatch, "watch-list", "w", "", "A comma-separated list of email addresses to add to the watch list for this record. This is for all customer facing communications.")
	rootCmd.PersistentFlags().StringVarP(&NoteWatch, "note-list", "n", "", "A comma-separated list of email addresses to add to the work note watch list for this record. This is for all internal (i.e., non-customer) facing communications and notes.")
	rootCmd.PersistentFlags().StringVarP(&state, "state", "s", "open", "The state of the record. Valid values are (o)pen or (r)esolved.")

	rootCmd.Flags().StringVarP(&RecordNumber, "record", "r", "", "Service Now REQ record number (required).")
	rootCmd.MarkFlagRequired("record")
}

func GetCredentials() error {
	path := KeyFile
	if path == "" {
		info, err := os.Stat(".snapi")
		if err == nil && info.Mode().IsRegular() {
			path = ".snapi"
		} else {
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("check local credentials: %w", err)
			}
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			path = filepath.Join(home, ".snapi", "credentials")
		}
	}
	viper.SetConfigFile(path)
	viper.SetConfigType("dotenv")

	if err := viper.ReadInConfig(); err != nil {
		return fmt.Errorf("read credentials %s: %w", path, err)
	}
	if viper.GetString("SNAPI_USERNAME") == "" || viper.GetString("SNAPI_PASSWORD") == "" {
		return fmt.Errorf("credentials %s must include SNAPI_USERNAME and SNAPI_PASSWORD", path)
	}
	return nil
}

func workNotesText(s string) string {
	return strings.ReplaceAll(html.EscapeString(s), "[", "&#91;")
}

func GetWorkNotes(args []string, stdin io.Reader, stdout, stderr io.Writer) (string, error) {
	// Get context of command being run.
	user, _ := user.Current()
	hostname, _ := os.Hostname()
	cwd, _ := os.Getwd()

	var stdoutBuf bytes.Buffer
	stdoutWriter := io.MultiWriter(stdout, &stdoutBuf)
	var stderrBuf bytes.Buffer
	stderrWriter := io.MultiWriter(stderr, &stderrBuf)

	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin = stdin
	cmd.Stdout = stdoutWriter
	cmd.Stderr = stderrWriter
	var commandErr error
	if err := cmd.Start(); err != nil {
		commandErr = fmt.Errorf("start wrapped command: %w", err)
	} else if err := cmd.Wait(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			commandErr = fmt.Errorf("wrapped command exited with status %d: %w", exitErr.ExitCode(), err)
		} else {
			commandErr = fmt.Errorf("wait for wrapped command: %w", err)
		}
	}

	notes := fmt.Sprintf("[code]Ran on <code>%s</code> by <code>%s</code> in <code>%s</code>.<br /><br /><b>Command: <code>%s</code></b><br /><br /><code>--- STDOUT ---</code><br /><br /><pre>%s</pre><br /><br /><code>--- STDERR ---</code><br /><br /><pre>%s</pre>[/code]",
		workNotesText(hostname), workNotesText(user.Username), workNotesText(cwd), workNotesText(strings.Join(args, " ")),
		strings.ReplaceAll(workNotesText(stdoutBuf.String()), "\n", "<br />"),
		strings.ReplaceAll(workNotesText(stderrBuf.String()), "\n", "<br />"))
	return notes, commandErr
}

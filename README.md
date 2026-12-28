<p align="center">
  <img src="img/logo.png" alt="snapi" style="width:300px;"/>
  <br />
  <a href="https://github.com/UWrc/snapi/actions/workflows/go.yml"><img src="https://github.com/UWrc/snapi/actions/workflows/go.yml/badge.svg?branch=main"></a>
</p>

# snapi

Snapi is a command-line tool that automates UW Connect updates by running infrastructure commands and posting their standard output and standard error to the Work Notes of an existing request (REQ) via API.

## API
Additional details about the UW Connect Simple Record Creation API can be found [here](https://uwconnect.uw.edu/kb?id=kb_article_view&sys_kb_id=ad5d6b9c9345c3104830f5aadd03d696).

## API Keys

Create `~/.snapi/credentials` as a dotenv file with `SNAPI_USERNAME` and
`SNAPI_PASSWORD`. Use `--key` to select another file. A legacy `~/.snapi`
credentials file is migrated automatically and preserved as `~/.snapi.backup`.
The credentials can be found in the team shared password manager.

## Build and install

Run `make` to build the local executable or `make install` to build and install
it at `/usr/local/sbin/snapi`. The default directory may require elevated
permissions. For a user-writable location, run `make install BINDIR="$HOME/.local/bin"`.
Makefile builds skip Git metadata stamping so installation does not require
access to the checkout's Git status.

## Usage

Run `snapi -h` for the file formats and current flag defaults, or `snapi -v`
or `snapi --version` to print the version.

### Command reference

```bash
$ snapi -h
snapi v0.1.2: Update an existing UW Connect request.

Usage:
  snapi [flags] [command]

Flags:
  -a, --assigned-to string          A single netID or email address for the primary contact working on the record.
      --close-code string           Yavin close-code ID or exact value for resolving a request. (default "Solved (Permanently)")
      --comments string             Comment visible to everyone on the ticket.
  -c, --configuration-item string   Configuration item. (default "hyak")
      --env string                  Yavin environment: test or prod. (default "prod")
  -h, --help                        help for snapi
  -k, --key string                  API key file.
  -n, --note-list string            Comma-separated email addresses for the internal work notes watch list.
  -r, --record string               Service Now REQ record number (required).
      --response-log-dir string     Append API requests and responses to a private daily log in this directory.
  -s, --state string                The state of the record. Valid values are (o)pen or (r)esolved. (default "open")
  -v, --version                     version for snapi
  -w, --watch-list string           A comma-separated list of email addresses to add to the watch list for this record. This is for all customer facing communications.
```

### Resolve a request

When resolving a REQ with `-s r`, supply `--comments` and use `--close-code`
if you need to override the configured default.
Verify the resulting state in UW Connect; Yavin's success response does not
confirm that the state was saved.
Pass the **ID** or exact **Value** to `--close-code`, not the display **Label**.
With the initial configuration, `--close-code 7` and
`--close-code 'Solved (Permanently)'` send the same value to Yavin.
Run `snapi close-codes` to print the list without credentials or an API request.
The table marks the configured default with `(default)`; omit that marker when
passing the value to `--close-code`.

| ID | Value | Label |
| ---: | --- | --- |
| 1 | Closed/Resolved by Caller | Customer Resolved |
| 2 | Converted | Converted |
| 3 | Merged | Merged |
| 4 | Not Solved (Not Reproducible) | Cancelled |
| 5 | Not Solved (Will Not Fix) | Incomplete |
| 6 | Rejected | Rejected |
| 7 | Solved (Permanently) (default) | Complete |
| 8 | Solved (Work Around) | Redirected |
| 9 | Transferred | Transferred |

```bash
# Use the numeric ID from the default list:
snapi -r REQ123 -s r --close-code 7 --comments 'Resolved after verification.'

# Or use the exact API value:
snapi -r REQ123 -s r --close-code 'Solved (Permanently)' --comments 'Resolved after verification.'
```

Comments are visible to everyone on the ticket. Command output is captured
separately as Work Notes, never copied into comments.

### Capture pipeline output

Pass the whole pipeline to `sh -c` so snapi captures the filtered output in
Work Notes. An unquoted `|` would be handled by the calling shell outside snapi.

```bash
snapi -r REQ123 -- sh -c 'ls -la | grep -F file.txt'
```

### Interactive commands

Snapi forwards its standard input to the wrapped command and continues to
display and capture the command's stdout and stderr in Work Notes. Input typed
at a prompt is not recorded directly; if the wrapped command echoes input to
stdout or stderr, that output is captured as usual.

Snapi does not create a PTY. Commands that read from inherited stdin may work
from an interactive terminal, but programs that require a PTY or terminal
control features are not supported. Snapi also does not arrange for Ansible or
another provisioning workflow to relay operator input. Before integrating an
interactive program such as `nanitch`, verify its actual prompt and accepted
answers in that workflow; snapi does not define or validate them.

If a wrapped command cannot start or exits unsuccessfully, snapi still attempts
the ticket update with the output collected so far, provided the work notes
pass validation and request setup succeeds. It reports the command failure
after a successful ticket update, and reports both failures if the ticket
update also fails.

### Configure defaults

On first run, snapi creates `~/.snapi/config` as JSON. It has two sections:
`configurationItems` maps CLI aliases to UW Connect display names, and
`closeCodes` maps Yavin close-code values to their display labels. In each
section, `default` must match a key in `values`.

Close-code numbers are assigned alphabetically by API value. Adding or removing
values can change the numbers, so use the exact value in scripts. An `ids`
section from an older config is ignored and can be removed.

To make Tillicum the default CI, change `configurationItems.default` from
`"hyak"` to `"tillicum"`. Edit just that line in the existing file; keep
the other CI entries and the `closeCodes` section. The CI section should
look like this:

```json
"configurationItems": {
  "default": "tillicum",
  "values": {
    "hyak": "High Performance Computing (Hyak)",
    "tillicum": "Tillicum",
    "kopah": "Kopah",
    "lolo": "Shared Central File System (lolo)"
  }
}
```

Run `snapi -h` to confirm that `--configuration-item` now shows `tillicum`
as the default. You can still override it for one request with `-c hyak`.
To change the default close code, edit `closeCodes.default` the same way.
Its initial value is `Solved (Permanently)`, and it applies only when resolving
a request.

## Notes

The Yavin 8.0 PROD endpoint is selected by default. Use `--env test`
with TEST credentials to select the TEST endpoint. Only existing REQ records
are supported.

Work notes are limited to 8,000 Unicode code points, including formatting and
command context. If the generated note exceeds this limit, the command has
already run, but no record update is sent. The server's character-counting
rules have not yet been verified. Command context and output use ServiceNow's
`[code]`-wrapped HTML formatting with separate stdout and stderr sections.

`snapi` sends `"state":"2"` (Open) or `"state":"6"` (Resolved) by default.
These strings changed the state in PROD testing; JSON integers did not, despite
the Yavin 8.0 field table documenting an integer.
Run `scripts/test-yavin-open.sh REQ_NUMBER` to test Open on a disposable TEST
request. Add `--resolved` before the REQ number to test Resolved with the
configured default close code. For an authorized disposable PROD request, put
`--prod` first. The script immediately sends one update with a comment; verify
the resulting state in UW Connect.

Use `--response-log-dir DIR` before the command to append an entry to
`yavin-response-YYYY-MM-DD.log` (one private file per local calendar day).
Each entry includes a timestamp with time zone, the full snapi invocation
(executable, flags, and any wrapped command) as a JSON argument array,
the exact request JSON, the HTTP status, and the raw
API response. Logs may contain sensitive command arguments and record data.
If the log cannot be opened, no API request is sent, though the command may
already have run. No entry is appended when no response is received.

## Version History

See the [changelog](CHANGELOG.md) for version history.

## Future Stuff

* Add a `--dry-run` option to the `snapi` command to test without making changes.
* There are probably some other bugs and features to poke at.
* Address some billing automation?



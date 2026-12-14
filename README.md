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

Create a `.snapi` file in the same location as the executable. This is a dot env file with the `SNAPI_USERNAME` and `SNAPI_PASSWORD` variables. The credentials can be found in the team shared password manager.

## Usage

Run `snapi -h` for additional information.

```bash
$ snapi -h
snapi v0.1.0: A command line tool to interact with the ServiceNow API.

Usage:
  snapi [flags] [command]

Flags:
  -a, --assigned-to string          A single netID or email address for the primary contact working on the record.
  -c, --configuration-item string   Configuration item (required). (default "hyak")
      --environment string          Yavin environment: test or prod. (default "prod")
  -h, --help                        help for snapi
  -k, --key string                  API key file.
  -n, --note-list string            A comma-separated list of email addresses to add to the work note watch list for this record. This is for all internal (i.e., non-customer) facing communications and notes.
  -r, --record string               Service Now REQ record number (required).
      --response-log-dir string     Write API responses to private files in this directory.
  -s, --state string                The state of the record. Valid values are (o)pen or (r)esolved. (default "open")
  -w, --watch-list string           A comma-separated list of email addresses to add to the watch list for this record. This is for all customer facing communications.
$ 
```

## Notes

The Yavin 8.0 PROD endpoint is selected by default. Use `--environment test`
with TEST credentials to select the TEST endpoint. Only existing REQ records
are supported.

Work notes are limited to 8,000 Unicode code points, including formatting and
command context. If the generated note exceeds this limit, the command has
already run, but no record update is sent. The server's character-counting
rules have not yet been verified. Command context and output use ServiceNow's
`[code]`-wrapped HTML formatting with separate stdout and stderr sections.

Use `--response-log-dir DIR` before the command to save the HTTP status and
raw API response in a new file. The directory is created if needed; new
directories and files are owner-only. Logs may contain sensitive record data.
If the directory or log file cannot be created, no API request is sent, though
the command may already have run. The response log is not written when no
response is received.

## Version History

See the [changelog](CHANGELOG.md) for version history.

## Future Stuff

* Add a `--dry-run` option to the `snapi` command to test without making changes.
* There are probably some other bugs and features to poke at.
* Address some billing automation?
* Support pipe operator within command 



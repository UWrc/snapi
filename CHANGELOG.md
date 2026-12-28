# Changelog

## 0.1.2

- Added `-v` and `--version` to print the version.
- Send Yavin REQ state updates as JSON strings: `"2"` for Open and `"6"` for
  Resolved. In PROD testing, strings were required for both transitions:
  JSON numbers `2` and `6` returned success without changing the state.
  The [Yavin 8.0 API documentation](https://uwconnect.uw.edu/kb?id=kb_article_view&sys_kb_id=ad5d6b9c9345c3104830f5aadd03d696)
  lists `state` as an integer, but its REQ JSON example shows an empty string
  placeholder. The new default follows the observed PROD behavior, not the
  documented field type.
- Removed the manual-resolution warning. A Yavin success response still does
  not confirm that the state was saved; verify it in UW Connect.

## 0.1.1

- Response logging now appends timestamped entries to one private file per
  day, including the full snapi invocation, request JSON, HTTP status, and response.

- Report Yavin's success status without claiming that the requested state
  was saved. For resolution requests, warn that a Yavin API bug may require
  resolving the ticket manually.
- Added `--close-code` and `--comments` for resolving requests. Comments are
  visible to everyone on the ticket and are separate from Work Notes.
- Added `snapi close-codes` to list close codes and their labels. Pass either
  the displayed number or the exact API value to `--close-code`. Numbers
  follow alphabetical value order and can change when the list changes.
- Added `~/.snapi/config` (JSON) for available CI aliases and close codes,
  with defaults shown in CLI help. The initial defaults are `hyak` and
  `Solved (Permanently)`; the latter applies only to resolution requests.
- Moved default credentials to `~/.snapi/credentials`. A legacy `~/.snapi`
  credentials file is migrated automatically and kept as a private backup.
- Documented how to capture pipeline output in Work Notes using `-- sh -c`.

## 0.1.0

- Updated request payloads for Yavin 8.0. The CLI now accepts only existing
  REQ records; INC and CHG record numbers are rejected.
- Added `--environment` to select Yavin TEST or PROD. PROD is the default.
- Validate generated work notes against an 8,000 Unicode code point limit,
  including formatting and command context, before sending the update.
- Check both the HTTP status and Yavin's result status before reporting
  success. Report API errors even when logging is disabled.
- Added optional `--response-log-dir` to save the HTTP status and raw
  response body to private files.

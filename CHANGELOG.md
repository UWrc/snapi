# Changelog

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

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

type choices struct {
	Default string            `json:"default"`
	Values  map[string]string `json:"values"`
}

type snapiConfig struct {
	CloseCodes         choices `json:"closeCodes"`
	ConfigurationItems choices `json:"configurationItems"`
}

var config = snapiConfig{
	CloseCodes: choices{"Solved (Permanently)", map[string]string{
		"Closed/Resolved by Caller":     "Customer Resolved",
		"Transferred":                   "Transferred",
		"Merged":                        "Merged",
		"Not Solved (Will Not Fix)":     "Incomplete",
		"Solved (Permanently)":          "Complete",
		"Rejected":                      "Rejected",
		"Converted":                     "Converted",
		"Solved (Work Around)":          "Redirected",
		"Not Solved (Not Reproducible)": "Cancelled",
	}},
	ConfigurationItems: choices{"hyak", map[string]string{
		"hyak":     "High Performance Computing (Hyak)",
		"tillicum": "Tillicum",
		"kopah":    "Kopah",
		"lolo":     "Shared Central File System (lolo)",
	}},
}

func writePrivateFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

func prepareConfig(home string, defaults snapiConfig) (snapiConfig, error) {
	dir := filepath.Join(home, ".snapi")
	info, err := os.Lstat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(dir, 0700); err != nil {
			return snapiConfig{}, err
		}
	case err != nil:
		return snapiConfig{}, err
	case info.Mode().IsRegular():
		credentials, err := os.ReadFile(dir)
		if err != nil {
			return snapiConfig{}, err
		}
		backup := dir + ".backup"
		if err := writePrivateFile(backup, credentials); err != nil {
			return snapiConfig{}, fmt.Errorf("save legacy credentials backup: %w", err)
		}
		if err := os.Remove(dir); err != nil {
			return snapiConfig{}, fmt.Errorf("move legacy credentials aside (backup at %s): %w", backup, err)
		}
		if err := os.Mkdir(dir, 0700); err != nil {
			return snapiConfig{}, fmt.Errorf("create config directory (credentials backup at %s): %w", backup, err)
		}
		if err := writePrivateFile(filepath.Join(dir, "credentials"), credentials); err != nil {
			return snapiConfig{}, fmt.Errorf("copy credentials (backup at %s): %w", backup, err)
		}
	case !info.IsDir():
		return snapiConfig{}, fmt.Errorf("%s must be a directory or a legacy credentials file", dir)
	}

	path := filepath.Join(dir, "config")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		data, err = json.MarshalIndent(defaults, "", "  ")
		if err != nil {
			return snapiConfig{}, err
		}
		if err := writePrivateFile(path, append(data, '\n')); err != nil && !errors.Is(err, os.ErrExist) {
			return snapiConfig{}, err
		}
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return snapiConfig{}, err
	}
	var loaded snapiConfig
	if err := json.Unmarshal(data, &loaded); err != nil {
		return snapiConfig{}, fmt.Errorf("parse %s: %w", path, err)
	}
	for name, group := range map[string]choices{"closeCodes": loaded.CloseCodes, "configurationItems": loaded.ConfigurationItems} {
		if group.Default == "" || group.Values[group.Default] == "" {
			return snapiConfig{}, fmt.Errorf("%s: %s.default must name a key in %s.values with a nonempty value", path, name, name)
		}
	}
	for value, label := range loaded.CloseCodes.Values {
		if _, err := strconv.Atoi(value); err == nil || value == "" || label == "" {
			return snapiConfig{}, fmt.Errorf("%s: close-code values must be nonempty and nonnumeric and have a display label (invalid entry %q)", path, value)
		}
	}
	return loaded, nil
}

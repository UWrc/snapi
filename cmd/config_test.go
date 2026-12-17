package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrepareConfigMigratesCredentials(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".snapi")
	const credentials = "SNAPI_USERNAME=test\nSNAPI_PASSWORD=test\n"
	if err := os.WriteFile(dir, []byte(credentials), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := prepareConfig(home, config)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir + ".backup", filepath.Join(dir, "credentials")} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != credentials {
			t.Fatalf("credentials not preserved at %s: %v", path, err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0077 != 0 {
			t.Fatalf("credentials not private at %s", path)
		}
	}
	if loaded.ConfigurationItems.Default != "hyak" || loaded.CloseCodes.Default != "Solved (Permanently)" {
		t.Fatal("initial config has unexpected defaults")
	}
	path := filepath.Join(dir, "config")
	custom := `{"closeCodes":{"default":"Merged","values":{"Merged":"Merged"}},"configurationItems":{"default":"custom","values":{"custom":"Custom CI"}}}`
	if err := os.WriteFile(path, []byte(custom), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err = prepareConfig(home, config)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ConfigurationItems.Default != "custom" || loaded.CloseCodes.Default != "Merged" {
		t.Fatal("custom defaults were not loaded")
	}
}

func TestCloseCodeNumbersFollowAlphabeticalOrder(t *testing.T) {
	codes := map[string]string{"Merged": "Merged", "Alpha": "New"}
	for input, want := range map[string]string{"2": "Merged", "Merged": "Merged", "1": "Alpha"} {
		if got, err := resolveCloseCode(codes, input); err != nil || got != want {
			t.Errorf("resolve(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	if _, err := resolveCloseCode(codes, "3"); err == nil {
		t.Error("unassigned ID was accepted")
	}
}

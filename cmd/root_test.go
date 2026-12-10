package cmd

import "testing"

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

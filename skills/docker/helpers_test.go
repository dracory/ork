package docker

import (
	"reflect"
	"testing"
)

func TestSplitShellFields(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected []string
		wantErr  bool
	}{
		{name: "empty", input: "", expected: nil},
		{name: "simple", input: "server --port 3000", expected: []string{"server", "--port", "3000"}},
		{name: "double quotes", input: `sh -c "echo hello && echo world"`, expected: []string{"sh", "-c", "echo hello && echo world"}},
		{name: "single quotes", input: `sh -c 'echo "hello"'`, expected: []string{"sh", "-c", `echo "hello"`}},
		{name: "escaped space", input: `server --name hello\ world`, expected: []string{"server", "--name", "hello world"}},
		{name: "empty quoted field", input: `cmd ""`, expected: []string{"cmd", ""}},
		{name: "unterminated single quote", input: `sh -c 'echo`, wantErr: true},
		{name: "unterminated double quote", input: `sh -c "echo`, wantErr: true},
		{name: "trailing escape", input: `cmd \`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fields, err := splitShellFields(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(fields, tt.expected) {
				t.Errorf("expected %#v, got %#v", tt.expected, fields)
			}
		})
	}
}

func TestEscapedCommandLinePreventsOuterShellEvaluation(t *testing.T) {
	line, err := escapedCommandLine("sh", "-c 'echo hello && echo world'; touch /tmp/pwned")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := `'sh' '-c' 'echo hello && echo world;' 'touch' '/tmp/pwned'`
	if line != expected {
		t.Errorf("expected %q, got %q", expected, line)
	}
}

func TestSplitCommaValues(t *testing.T) {
	values := splitCommaValues(" DEBUG=true, ,FOO=bar,")
	expected := []string{"DEBUG=true", "FOO=bar"}
	if !reflect.DeepEqual(values, expected) {
		t.Errorf("expected %#v, got %#v", expected, values)
	}
}

func TestArchiveEntryMatchesPlatformNormalizesARM64Variant(t *testing.T) {
	entry := archiveImageEntry{Platform: "linux/arm64"}
	if !archiveEntryMatchesPlatform(entry, "linux/arm64/v8") {
		t.Error("linux/arm64 archive entry should match linux/arm64/v8")
	}
}

func TestPlatformMatchesNormalizesDockerDefaultVariants(t *testing.T) {
	tests := []struct {
		actual    string
		requested string
		expected  bool
	}{
		{"linux/arm64", "linux/arm64/v8", true},
		{"linux/arm64/v8", "linux/arm64", true},
		{"linux/amd64", "linux/amd64/v1", true},
		{"linux/arm", "linux/arm/v7", true},
		{"linux/arm64/v9", "linux/arm64/v8", false},
		{"linux/arm64", "linux/arm64/v9", false},
		{"linux/amd64", "linux/arm64", false},
	}
	for _, tt := range tests {
		if got := platformMatches(tt.actual, tt.requested); got != tt.expected {
			t.Errorf("platformMatches(%q, %q) = %t, expected %t", tt.actual, tt.requested, got, tt.expected)
		}
	}
}

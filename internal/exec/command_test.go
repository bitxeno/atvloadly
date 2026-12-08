package exec

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRunWithExpiredDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	if err := CommandContext(ctx, "echo", "unreachable").Run(); !errors.Is(err, ErrCommandTimeout) {
		t.Fatalf("expected timeout before process start, got %v", err)
	}
}

// A secret argument is masked in the debug log while the process still gets
// the real value. -p carries a password for some subcommands and a package
// path for others, so masking is by value, not by position.
func TestCommand_LogLineMasksSecrets(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		secrets []string
		want    string
	}{
		{
			name:    "password is masked",
			args:    []string{"certificate", "import", "-u", "user@example.com", "-p", "s3cret", "-i", "/tmp/a.p12"},
			secrets: []string{"s3cret"},
			want:    "plumesign certificate import -u user@example.com -p *** -i /tmp/a.p12",
		},
		{
			name:    "a path that is not a secret is kept",
			args:    []string{"sign", "-u", "user@example.com", "-p", "app.ipa"},
			secrets: []string{"other-secret"},
			want:    "plumesign sign -u user@example.com -p app.ipa",
		},
		{
			name:    "an empty secret matches nothing",
			args:    []string{"certificate", "import", "-p", "", "-i", "/tmp/a.p12"},
			secrets: []string{""},
			want:    "plumesign certificate import -p  -i /tmp/a.p12",
		},
		{
			name:    "every occurrence is masked",
			args:    []string{"login", "-u", "user", "-p", "twice", "--again", "twice"},
			secrets: []string{"twice"},
			want:    "plumesign login -u user -p *** --again ***",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cmd := NewCommand("plumesign", tc.args...).WithSecret(tc.secrets...)
			if got := cmd.logLine(); got != tc.want {
				t.Fatalf("logLine() = %q, want %q", got, tc.want)
			}
			// The real argument list is untouched.
			if strings.Join(cmd.Args, "\x00") != strings.Join(tc.args, "\x00") {
				t.Fatalf("Args changed: %q", cmd.Args)
			}
		})
	}
}

func TestCommand_CombinedOutput(t *testing.T) {
	cmd := NewCommand("echo", "hello world")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("Expected no error, got %v", err)
	}
	if strings.TrimSpace(string(output)) != "hello world" {
		t.Errorf("Expected 'hello world', got '%s'", strings.TrimSpace(string(output)))
	}

	// Test timeout
	cmd = NewCommand("sleep", "2").WithTimeout(1 * time.Second)
	_, err = cmd.CombinedOutput()
	if err == nil {
		t.Errorf("Expected timeout error, got nil")
	}

	// Test error parsing
	// Simulate a command that outputs "error: something went wrong"
	cmd = NewCommand("sh", "-c", "echo 'Error: something went wrong' && exit 1")
	_, err = cmd.CombinedOutput()
	if err == nil {
		t.Errorf("Expected error, got nil")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "something went wrong") {
		t.Errorf("Expected error to contain 'something went wrong', got '%v'", err)
	}
}

// Output returns standard output alone: logs on standard error must not mix
// into machine-readable output, and supply the error message on failure.
func TestCommand_Output(t *testing.T) {
	output, err := NewCommand("sh", "-c", `echo '{"ok":true}'; echo "INFO noise" >&2`).Output()
	if err != nil {
		t.Fatalf("Output() error = %v", err)
	}
	if got := strings.TrimSpace(string(output)); got != `{"ok":true}` {
		t.Fatalf("Output() = %q, want only standard output", got)
	}

	_, err = NewCommand("sh", "-c", `echo "Error: account not found" >&2; exit 1`).Output()
	if err == nil || err.Error() != "error: account not found" {
		t.Fatalf("Output() error = %v, want the error line of standard error", err)
	}

	_, err = NewCommand("sleep", "2").WithTimeout(100 * time.Millisecond).Output()
	if !errors.Is(err, ErrCommandTimeout) {
		t.Fatalf("Output() error = %v, want ErrCommandTimeout", err)
	}
}

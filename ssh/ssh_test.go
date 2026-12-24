package ssh

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/dracory/ork/types"
)

// TestClient_Connect_EmptyHost verifies that Connect returns an error when host is empty.
func TestClient_Connect_EmptyHost(t *testing.T) {
	client := NewClient("", "22", "root", "id_rsa")

	err := client.Connect()
	if err == nil {
		t.Fatal("Expected Connect to return error for empty host, got nil")
	}

	if err.Error() != "host cannot be empty" {
		t.Errorf("Expected error message 'host cannot be empty', got: %v", err)
	}
}

// TestClient_Connect_ValidHost verifies that Connect proceeds with valid host.
// Note: This test will fail to actually connect since there's no real SSH server,
// but it verifies the empty host check doesn't trigger for valid hosts.
func TestClient_Connect_ValidHost(t *testing.T) {
	client := NewClient("localhost", "22", "root", "id_rsa")

	// This will fail to connect (no real server), but should NOT fail with "host cannot be empty"
	err := client.Connect()
	if err != nil {
		// Expected to fail (no SSH server running), but should NOT be "host cannot be empty"
		if err.Error() == "host cannot be empty" {
			t.Error("Connect should not fail with 'host cannot be empty' when host is provided")
		}
	}
}

// TestNewClient_DefaultPort verifies that NewClient defaults port to "22" when empty.
func TestNewClient_DefaultPort(t *testing.T) {
	client := NewClient("localhost", "", "root", "id_rsa")

	if client.port != "22" {
		t.Errorf("Expected port to default to '22', got %q", client.port)
	}
}

// TestNewClient_CustomPort verifies that NewClient uses provided port.
func TestNewClient_CustomPort(t *testing.T) {
	client := NewClient("localhost", "2222", "root", "id_rsa")

	if client.port != "2222" {
		t.Errorf("Expected port to be '2222', got %q", client.port)
	}
}

// TestNewClient_StoresValues verifies that NewClient stores all provided values.
func TestNewClient_StoresValues(t *testing.T) {
	client := NewClient("server.example.com", "2222", "deploy", "production.prv")

	if client.host != "server.example.com" {
		t.Errorf("Expected host to be 'server.example.com', got %q", client.host)
	}

	if client.user != "deploy" {
		t.Errorf("Expected user to be 'deploy', got %q", client.user)
	}

	// keyPath should be resolved to full path
	if client.keyPath == "" {
		t.Error("Expected keyPath to be non-empty")
	}

	if client.keyPath == "production.prv" {
		t.Error("Expected keyPath to be resolved to full path, not just filename")
	}
}

// TestClassifySSHError_HostKeyUnknown verifies detection of unknown host key errors.
func TestClassifySSHError_HostKeyUnknown(t *testing.T) {
	err := errors.New("ssh: handshake failed: knownhosts: key is unknown")
	classified := classifySSHError(err)

	if classified == nil {
		t.Fatal("Expected classified error, got nil")
	}

	errStr := classified.Error()
	if !contains(errStr, "host key verification failed") {
		t.Errorf("Expected error to contain 'host key verification failed', got: %v", errStr)
	}
	if !contains(errStr, "known_hosts") {
		t.Errorf("Expected error to contain 'known_hosts', got: %v", errStr)
	}
}

// TestClassifySSHError_HostKeyMismatch verifies detection of host key mismatch errors.
func TestClassifySSHError_HostKeyMismatch(t *testing.T) {
	err := errors.New("ssh: handshake failed: knownhosts: key mismatch")
	classified := classifySSHError(err)

	if classified == nil {
		t.Fatal("Expected classified error, got nil")
	}

	errStr := classified.Error()
	if !contains(errStr, "host key verification failed") {
		t.Errorf("Expected error to contain 'host key verification failed', got: %v", errStr)
	}
	if !contains(errStr, "man-in-the-middle") {
		t.Errorf("Expected error to contain 'man-in-the-middle', got: %v", errStr)
	}
}

// TestClassifySSHError_HostKeyRevoked verifies detection of revoked host key errors.
func TestClassifySSHError_HostKeyRevoked(t *testing.T) {
	err := errors.New("ssh: handshake failed: knownhosts: key is revoked")
	classified := classifySSHError(err)

	if classified == nil {
		t.Fatal("Expected classified error, got nil")
	}

	errStr := classified.Error()
	if !contains(errStr, "host key verification failed") {
		t.Errorf("Expected error to contain 'host key verification failed', got: %v", errStr)
	}
	if !contains(errStr, "revoked") {
		t.Errorf("Expected error to contain 'revoked', got: %v", errStr)
	}
}

// TestClassifySSHError_AuthenticationFailed verifies detection of authentication failures.
func TestClassifySSHError_AuthenticationFailed(t *testing.T) {
	err := errors.New("ssh: unable to authenticate, attempted methods [none publickey], no supported methods remain")
	classified := classifySSHError(err)

	if classified == nil {
		t.Fatal("Expected classified error, got nil")
	}

	errStr := classified.Error()
	if !contains(errStr, "authentication failed") {
		t.Errorf("Expected error to contain 'authentication failed', got: %v", errStr)
	}
	if !contains(errStr, "SSH key") {
		t.Errorf("Expected error to contain 'SSH key', got: %v", errStr)
	}
}

// TestClassifySSHError_ConnectionRefused verifies detection of connection refused errors.
func TestClassifySSHError_ConnectionRefused(t *testing.T) {
	err := errors.New("dial tcp 127.0.0.1:22: connect: connection refused")
	classified := classifySSHError(err)

	if classified == nil {
		t.Fatal("Expected classified error, got nil")
	}

	errStr := classified.Error()
	if !contains(errStr, "connection refused") {
		t.Errorf("Expected error to contain 'connection refused', got: %v", errStr)
	}
}

// TestClassifySSHError_Timeout verifies detection of timeout errors.
func TestClassifySSHError_Timeout(t *testing.T) {
	err := errors.New("dial tcp 127.0.0.1:22: i/o timeout")
	classified := classifySSHError(err)

	if classified == nil {
		t.Fatal("Expected classified error, got nil")
	}

	errStr := classified.Error()
	if !contains(errStr, "connection timeout") {
		t.Errorf("Expected error to contain 'connection timeout', got: %v", errStr)
	}
}

// TestClassifySSHError_NetworkUnreachable verifies detection of network errors.
func TestClassifySSHError_NetworkUnreachable(t *testing.T) {
	err := errors.New("dial tcp 127.0.0.1:22: network is unreachable")
	classified := classifySSHError(err)

	if classified == nil {
		t.Fatal("Expected classified error, got nil")
	}

	errStr := classified.Error()
	if !contains(errStr, "network error") {
		t.Errorf("Expected error to contain 'network error', got: %v", errStr)
	}
}

// TestClassifySSHError_UnknownError verifies that unknown errors are returned as-is.
func TestClassifySSHError_UnknownError(t *testing.T) {
	err := errors.New("some unknown error")
	classified := classifySSHError(err)

	if classified == nil {
		t.Fatal("Expected classified error, got nil")
	}

	if classified.Error() != "some unknown error" {
		t.Errorf("Expected error to be unchanged, got: %v", classified.Error())
	}
}

// TestClassifySSHError_Nil verifies that nil error is handled.
func TestClassifySSHError_Nil(t *testing.T) {
	classified := classifySSHError(nil)

	if classified != nil {
		t.Errorf("Expected nil error to remain nil, got: %v", classified)
	}
}

// contains is a test helper function to check if a string contains a substring.
func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > len(substr) && findSubstring(s, substr))
}

// findSubstring is a test helper function for substring search.
func findSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// TestRun_CommandChdir verifies that command-level Chdir is respected.
func TestRun_CommandChdir(t *testing.T) {
	var capturedCmd types.Command
	SetRunSingleCommandFunc(func(host, port, user, key string, cmd types.Command, kexAlgorithms []string, hostKeyAlgorithms []string, becomePassword string, becomePrompt string, becomeSuccess string) (string, error) {
		capturedCmd = cmd
		return "output", nil
	})
	defer SetRunSingleCommandFunc(nil)

	cfg := types.NodeConfig{
		SSHHost:      "localhost",
		SSHPort:      "22",
		SSHLogin:     "root",
		SSHKey:       "test",
		Chdir:        "/config/dir",
		IsDryRunMode: false,
		Logger:       slog.Default(),
	}

	cmd := types.Command{
		Command:     "ls -la",
		Description: "List files",
		Chdir:       "/command/dir",
		Required:    true,
	}

	Run(cfg, cmd)

	// Command-level Chdir should take precedence
	if capturedCmd.Command != "cd '/command/dir' && ls -la" {
		t.Errorf("Expected command to be wrapped with command-level chdir, got: %s", capturedCmd.Command)
	}
}

// TestRun_ConfigChdir verifies that config-level Chdir is used when command-level is not set.
func TestRun_ConfigChdir(t *testing.T) {
	var capturedCmd types.Command
	SetRunSingleCommandFunc(func(host, port, user, key string, cmd types.Command, kexAlgorithms []string, hostKeyAlgorithms []string, becomePassword string, becomePrompt string, becomeSuccess string) (string, error) {
		capturedCmd = cmd
		return "output", nil
	})
	defer SetRunSingleCommandFunc(nil)

	cfg := types.NodeConfig{
		SSHHost:      "localhost",
		SSHPort:      "22",
		SSHLogin:     "root",
		SSHKey:       "test",
		Chdir:        "/config/dir",
		IsDryRunMode: false,
		Logger:       slog.Default(),
	}

	cmd := types.Command{
		Command:     "ls -la",
		Description: "List files",
		Required:    true,
	}

	Run(cfg, cmd)

	// Config-level Chdir should be used
	if capturedCmd.Command != "cd '/config/dir' && ls -la" {
		t.Errorf("Expected command to be wrapped with config-level chdir, got: %s", capturedCmd.Command)
	}
}

// TestRun_CommandBecomeUser verifies that command-level BecomeUser is respected.
func TestRun_CommandBecomeUser(t *testing.T) {
	var capturedCmd types.Command
	SetRunSingleCommandFunc(func(host, port, user, key string, cmd types.Command, kexAlgorithms []string, hostKeyAlgorithms []string, becomePassword string, becomePrompt string, becomeSuccess string) (string, error) {
		capturedCmd = cmd
		return "output", nil
	})
	defer SetRunSingleCommandFunc(nil)

	cfg := types.NodeConfig{
		SSHHost:      "localhost",
		SSHPort:      "22",
		SSHLogin:     "root",
		SSHKey:       "test",
		BecomeUser:   "config-user",
		IsDryRunMode: false,
		Logger:       slog.Default(),
	}

	cmd := types.Command{
		Command:     "psql -l",
		Description: "List databases",
		BecomeUser:  "postgres",
		Required:    true,
	}

	Run(cfg, cmd)

	// Command-level BecomeUser should take precedence
	// No BecomePassword set → sudo -H -n (fail-fast path)
	if capturedCmd.Command != "sudo -H -n -u 'postgres' psql -l" {
		t.Errorf("Expected command to be wrapped with command-level become user, got: %s", capturedCmd.Command)
	}
}

// TestRun_BecomeUserSameAsSSHLoginSkipsSudo verifies that escalation is not
// wrapped in sudo when the SSH session already has the requested identity.
func TestRun_BecomeUserSameAsSSHLoginSkipsSudo(t *testing.T) {
	var capturedCmd types.Command
	var capturedBecomePassword string
	SetRunSingleCommandFunc(func(host, port, user, key string, cmd types.Command, kexAlgorithms []string, hostKeyAlgorithms []string, becomePassword string, becomePrompt string, becomeSuccess string) (string, error) {
		capturedCmd = cmd
		capturedBecomePassword = becomePassword
		return "output", nil
	})
	defer SetRunSingleCommandFunc(nil)

	cfg := types.NodeConfig{
		SSHHost:        "localhost",
		SSHPort:        "22",
		SSHLogin:       "root",
		SSHKey:         "test",
		BecomePassword: "unused-secret",
		IsDryRunMode:   false,
		Logger:         slog.Default(),
	}

	cmd := types.Command{
		Command:    "docker info",
		BecomeUser: "root",
		Required:   true,
	}

	_, err := Run(cfg, cmd)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if capturedCmd.Command != "docker info" {
		t.Errorf("expected command without sudo, got: %s", capturedCmd.Command)
	}
	if capturedBecomePassword != "" {
		t.Error("become password must not be used when no escalation is needed")
	}
}

// TestRun_ConfigBecomeUser verifies that config-level BecomeUser is used when command-level is not set.
func TestRun_ConfigBecomeUser(t *testing.T) {
	var capturedCmd types.Command
	SetRunSingleCommandFunc(func(host, port, user, key string, cmd types.Command, kexAlgorithms []string, hostKeyAlgorithms []string, becomePassword string, becomePrompt string, becomeSuccess string) (string, error) {
		capturedCmd = cmd
		return "output", nil
	})
	defer SetRunSingleCommandFunc(nil)

	cfg := types.NodeConfig{
		SSHHost:      "localhost",
		SSHPort:      "22",
		SSHLogin:     "root",
		SSHKey:       "test",
		BecomeUser:   "config-user",
		IsDryRunMode: false,
		Logger:       slog.Default(),
	}

	cmd := types.Command{
		Command:     "psql -l",
		Description: "List databases",
		Required:    true,
	}

	Run(cfg, cmd)

	// Config-level BecomeUser should be used
	// No BecomePassword set → sudo -H -n (fail-fast path)
	if capturedCmd.Command != "sudo -H -n -u 'config-user' psql -l" {
		t.Errorf("Expected command to be wrapped with config-level become user, got: %s", capturedCmd.Command)
	}
}

// TestRun_CombinedChdirAndBecomeUser verifies that Chdir and BecomeUser work together.
func TestRun_CombinedChdirAndBecomeUser(t *testing.T) {
	var capturedCmd types.Command
	SetRunSingleCommandFunc(func(host, port, user, key string, cmd types.Command, kexAlgorithms []string, hostKeyAlgorithms []string, becomePassword string, becomePrompt string, becomeSuccess string) (string, error) {
		capturedCmd = cmd
		return "output", nil
	})
	defer SetRunSingleCommandFunc(nil)

	cfg := types.NodeConfig{
		SSHHost:      "localhost",
		SSHPort:      "22",
		SSHLogin:     "root",
		SSHKey:       "test",
		IsDryRunMode: false,
		Logger:       slog.Default(),
	}

	cmd := types.Command{
		Command:     "psql -l",
		Description: "List databases",
		Chdir:       "/var/lib/postgresql",
		BecomeUser:  "postgres",
		Required:    true,
	}

	Run(cfg, cmd)

	// Should wrap with cd first (outside sudo), then become
	// No BecomePassword set → sudo -H -n (fail-fast path)
	expected := "cd '/var/lib/postgresql' && sudo -H -n -u 'postgres' psql -l"
	if capturedCmd.Command != expected {
		t.Errorf("Expected command to be wrapped with chdir and become user, got: %s", capturedCmd.Command)
	}
}

// TestRun_RequiredFalse_SuppressesExitError verifies that Required=false
// suppresses non-zero exit errors (the command ran but exited non-zero,
// which is a valid result for commands like `test -d` or `systemctl is-active`).
// Connection/session failures must still propagate — see
// TestRun_RequiredFalse_PropagatesConnectionError.
func TestRun_RequiredFalse_SuppressesExitError(t *testing.T) {
	SetRunSingleCommandFunc(func(host, port, user, key string, cmd types.Command, kexAlgorithms []string, hostKeyAlgorithms []string, becomePassword string, becomePrompt string, becomeSuccess string) (string, error) {
		return "some output", NewExitError()
	})
	defer SetRunSingleCommandFunc(nil)

	cfg := types.NodeConfig{
		SSHHost:      "localhost",
		SSHPort:      "22",
		SSHLogin:     "root",
		SSHKey:       "test",
		IsDryRunMode: false,
		Logger:       slog.Default(),
	}

	cmd := types.Command{
		Command:     "some-command",
		Description: "Non-critical command",
		Required:    false,
	}

	output, err := Run(cfg, cmd)

	// Should not return error when Required=false and command exited non-zero
	if err != nil {
		t.Errorf("Expected exit error to be suppressed when Required=false, got: %v", err)
	}
	// Output should still be returned
	if output != "some output" {
		t.Errorf("Expected output to be 'some output', got: %s", output)
	}
}

// TestRun_RequiredFalse_PropagatesConnectionError verifies that Required=false
// does NOT suppress connection/session failures (host key verification, auth,
// network, timeout). Such errors mean the command never ran, so a non-zero
// exit cannot be assumed. This is the regression test for the silent-success
// bug where apt-update reported "Package database updated" on a host key
// verification failure.
func TestRun_RequiredFalse_PropagatesConnectionError(t *testing.T) {
	connErr := errors.New("ssh: handshake failed: knownhosts: key is unknown")
	SetRunSingleCommandFunc(func(host, port, user, key string, cmd types.Command, kexAlgorithms []string, hostKeyAlgorithms []string, becomePassword string, becomePrompt string, becomeSuccess string) (string, error) {
		return "", connErr
	})
	defer SetRunSingleCommandFunc(nil)

	cfg := types.NodeConfig{
		SSHHost:      "localhost",
		SSHPort:      "22",
		SSHLogin:     "root",
		SSHKey:       "test",
		IsDryRunMode: false,
		Logger:       slog.Default(),
	}

	cmd := types.Command{
		Command:     "apt-get update -y",
		Description: "Update package database",
		Required:    false,
	}

	_, err := Run(cfg, cmd)

	// Connection failures must propagate even when Required=false
	if err == nil {
		t.Error("Expected connection error to propagate when Required=false, got nil")
	}
	if err != connErr {
		t.Errorf("Expected error to be the connection error, got: %v", err)
	}
}

// TestRun_RequiredTrue_PropagatesConnectionError verifies that Required=true
// propagates connection/session failures (unchanged behavior; this test
// documents the contract alongside the Required=false case).
func TestRun_RequiredTrue_PropagatesConnectionError(t *testing.T) {
	connErr := errors.New("ssh: handshake failed: knownhosts: key is unknown")
	SetRunSingleCommandFunc(func(host, port, user, key string, cmd types.Command, kexAlgorithms []string, hostKeyAlgorithms []string, becomePassword string, becomePrompt string, becomeSuccess string) (string, error) {
		return "", connErr
	})
	defer SetRunSingleCommandFunc(nil)

	cfg := types.NodeConfig{
		SSHHost:      "localhost",
		SSHPort:      "22",
		SSHLogin:     "root",
		SSHKey:       "test",
		IsDryRunMode: false,
		Logger:       slog.Default(),
	}

	cmd := types.Command{
		Command:     "apt-get update -y",
		Description: "Update package database",
		Required:    true,
	}

	_, err := Run(cfg, cmd)

	if err == nil {
		t.Error("Expected connection error to propagate when Required=true, got nil")
	}
	if err != connErr {
		t.Errorf("Expected error to be the connection error, got: %v", err)
	}
}

// TestRun_RequiredTrue_PropagatesError verifies that Required=true propagates errors.
func TestRun_RequiredTrue_PropagatesError(t *testing.T) {
	SetRunSingleCommandFunc(func(host, port, user, key string, cmd types.Command, kexAlgorithms []string, hostKeyAlgorithms []string, becomePassword string, becomePrompt string, becomeSuccess string) (string, error) {
		return "", errors.New("command failed")
	})
	defer SetRunSingleCommandFunc(nil)

	cfg := types.NodeConfig{
		SSHHost:      "localhost",
		SSHPort:      "22",
		SSHLogin:     "root",
		SSHKey:       "test",
		IsDryRunMode: false,
		Logger:       slog.Default(),
	}

	cmd := types.Command{
		Command:     "some-command",
		Description: "Critical command",
		Required:    true,
	}

	_, err := Run(cfg, cmd)

	// Should return error when Required=true
	if err == nil {
		t.Error("Expected error to be propagated when Required=true")
	}
	if err.Error() != "command failed" {
		t.Errorf("Expected error to be 'command failed', got: %v", err)
	}
}

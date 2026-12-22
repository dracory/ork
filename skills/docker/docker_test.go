package docker

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

func dockerTestConfig() types.NodeConfig {
	return types.NodeConfig{
		SSHHost:  "test.example.com",
		SSHPort:  "22",
		SSHLogin: "testuser",
		SSHKey:   "test_key",
		Args:     map[string]string{},
		Logger:   slog.Default(),
	}
}

func mockSSHRun(t *testing.T, handler func(types.Command) (string, error)) *[]string {
	t.Helper()
	commands := []string{}
	ssh.SetRunFunc(func(cfg types.NodeConfig, cmd types.Command) (string, error) {
		commands = append(commands, cmd.Command)
		if handler == nil {
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
		return handler(cmd)
	})
	t.Cleanup(func() { ssh.SetRunFunc(nil) })
	return &commands
}

func commandsContain(commands []string, expected string) bool {
	for _, command := range commands {
		if strings.Contains(command, expected) {
			return true
		}
	}
	return false
}

func TestConstructorsUseExpectedIDs(t *testing.T) {
	tests := []struct {
		id    string
		skill types.RunnableInterface
	}{
		{skills.IDDockerInstall, NewDockerInstall()},
		{skills.IDDockerPull, NewDockerPull()},
		{skills.IDDockerTag, NewDockerTag()},
		{skills.IDDockerImport, NewDockerImport()},
		{skills.IDDockerLoad, NewDockerLoad()},
		{skills.IDDockerRun, NewDockerRun()},
		{skills.IDDockerStop, NewDockerStop()},
		{skills.IDDockerRestart, NewDockerRestart()},
		{skills.IDDockerRm, NewDockerRm()},
		{skills.IDDockerRmi, NewDockerRmi()},
		{skills.IDDockerExec, NewDockerExec()},
		{skills.IDDockerPs, NewDockerPs()},
		{skills.IDDockerImages, NewDockerImages()},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			if tt.skill.GetID() != tt.id {
				t.Errorf("expected ID %q, got %q", tt.id, tt.skill.GetID())
			}
			if tt.skill.GetDescription() == "" {
				t.Error("expected a non-empty description")
			}
		})
	}
}

func TestDryRunBehavior(t *testing.T) {
	cfg := dockerTestConfig()
	cfg.IsDryRunMode = true

	tests := []struct {
		name        string
		skill       types.RunnableInterface
		wantChanged bool
	}{
		{"install", NewDockerInstall(), true},
		{"pull", NewDockerPull().SetImage("nginx:alpine"), true},
		{"tag", NewDockerTag().SetSource("nginx:alpine").SetTarget("nginx:copy"), true},
		{"import", NewDockerImport().SetTarball("/tmp/rootfs.tar").SetImage("app:v1"), true},
		{"load", NewDockerLoad().SetTarball("/tmp/images.tar"), true},
		{"run", NewDockerRun().SetName("app").SetImage("nginx:alpine"), true},
		{"stop", NewDockerStop().SetName("app"), true},
		{"restart", NewDockerRestart().SetName("app"), true},
		{"rm", NewDockerRm().SetName("app"), true},
		{"rmi", NewDockerRmi().SetImage("nginx:alpine"), true},
		{"exec", NewDockerExec().SetName("app").SetCommand("true"), true},
		{"ps", NewDockerPs(), false},
		{"images", NewDockerImages(), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.skill.SetNodeConfig(cfg)
			result := tt.skill.Run()
			if result.Error != nil {
				t.Fatalf("expected no dry-run error, got: %v", result.Error)
			}
			if result.Changed != tt.wantChanged {
				t.Errorf("expected Changed=%t, got %t", tt.wantChanged, result.Changed)
			}
		})
	}
}

func TestMissingRequiredArguments(t *testing.T) {
	cfg := dockerTestConfig()
	tests := []struct {
		name  string
		skill types.RunnableInterface
	}{
		{"pull", NewDockerPull()},
		{"tag", NewDockerTag()},
		{"import", NewDockerImport()},
		{"load", NewDockerLoad()},
		{"run", NewDockerRun()},
		{"stop", NewDockerStop()},
		{"restart", NewDockerRestart()},
		{"rm", NewDockerRm()},
		{"rmi", NewDockerRmi()},
		{"exec", NewDockerExec()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.skill.SetNodeConfig(cfg)
			result := tt.skill.Run()
			if result.Error == nil {
				t.Fatal("expected a validation error")
			}
			if result.Changed {
				t.Error("validation failures must not report changes")
			}
		})
	}
}

func TestDockerRunBuildRunCommandEscapesAllUserInput(t *testing.T) {
	skill := NewDockerRun().
		SetName("myapp").
		SetImage("nginx:alpine").
		SetPorts("8080:80,443:443").
		SetEnv("DEBUG=true").
		SetVolumes("/srv/app:/app").
		SetNetwork("frontend").
		SetUser("www-data").
		SetWorkdir("/app").
		SetCommand("sh").
		SetCommandArgs(`-c "echo hello && echo world"`)

	command, err := skill.buildRunCommand()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := `docker run --name 'myapp' -d --restart 'unless-stopped' -p '8080:80' -p '443:443' -e 'DEBUG=true' -v '/srv/app:/app' --network 'frontend' --user 'www-data' --workdir '/app' 'nginx:alpine' 'sh' '-c' 'echo hello && echo world'`
	if command != expected {
		t.Errorf("expected command:\n%s\ngot:\n%s", expected, command)
	}
}

func TestDockerRunAlreadyRunningIsUnchanged(t *testing.T) {
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch cmd.Command {
		case "docker info >/dev/null 2>&1":
			return "", nil
		case "docker ps --format '{{.Names}}'":
			return "myapp\n", nil
		default:
			return "", errors.New("unexpected command")
		}
	})

	skill := NewDockerRun().SetName("myapp").SetImage("nginx:alpine")
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if result.Changed {
		t.Error("expected running container to be unchanged")
	}
	if commandsContain(*commands, "docker run ") {
		t.Error("docker run must not execute for an already running container")
	}
}

func TestDockerRunCreatesContainerAndPullsMissingImage(t *testing.T) {
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker ps --format '{{.Names}}'":
			return "", nil
		case cmd.Command == "docker ps -a --format '{{.Names}}'":
			return "", nil
		case strings.HasPrefix(cmd.Command, "docker image inspect --format"):
			return `["nginx:alpine@sha256:abc"]`, nil
		case cmd.Command == "docker image inspect 'nginx:alpine' >/dev/null 2>&1":
			return "", errors.New("not found")
		case cmd.Command == "docker pull 'nginx:alpine'":
			return "pulled", nil
		case strings.HasPrefix(cmd.Command, "docker run "):
			return "container-id", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerRun().SetName("myapp").SetImage("nginx:alpine")
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if !result.Changed {
		t.Error("expected creation to report a change")
	}
	if !commandsContain(*commands, "docker pull 'nginx:alpine'") {
		t.Error("expected missing image to be pulled")
	}
	expectedRun := `docker run --name 'myapp' -d --restart 'unless-stopped' 'nginx:alpine'`
	if !commandsContain(*commands, expectedRun) {
		t.Errorf("expected docker run command %q in %#v", expectedRun, *commands)
	}
	if result.Details["repo-digest"] != "nginx:alpine@sha256:abc" {
		t.Errorf("expected repo digest in details, got %#v", result.Details)
	}
}

func TestDockerRunStartsStoppedContainer(t *testing.T) {
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker ps --format '{{.Names}}'":
			return "", nil
		case cmd.Command == "docker ps -a --format '{{.Names}}'":
			return "myapp\n", nil
		case strings.HasPrefix(cmd.Command, "docker image inspect --format"):
			return `null`, nil
		case cmd.Command == "docker image inspect 'nginx:alpine' >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker start 'myapp'":
			return "myapp", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerRun().SetName("myapp").SetImage("nginx:alpine")
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if !result.Changed {
		t.Error("expected starting a stopped container to report a change")
	}
	if !commandsContain(*commands, "docker start 'myapp'") {
		t.Error("expected existing stopped container to be started")
	}
	if commandsContain(*commands, "docker run ") {
		t.Error("docker run must not execute for an existing stopped container")
	}
}

func TestDockerPullSkipsExistingImage(t *testing.T) {
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch cmd.Command {
		case "docker info >/dev/null 2>&1":
			return "", nil
		case "docker image inspect 'nginx:alpine' >/dev/null 2>&1":
			return "", nil
		default:
			return "", errors.New("unexpected command")
		}
	})

	skill := NewDockerPull().SetImage("nginx:alpine")
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if result.Changed {
		t.Error("expected existing image to be unchanged")
	}
	if commandsContain(*commands, "docker pull") {
		t.Error("docker pull must not execute for an existing image")
	}
}

func TestDockerTagCreatesMissingTarget(t *testing.T) {
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch cmd.Command {
		case "docker info >/dev/null 2>&1":
			return "", nil
		case "docker image inspect 'nginx:alpine' >/dev/null 2>&1":
			return "", nil
		case "docker image inspect 'nginx:copy' >/dev/null 2>&1":
			return "", errors.New("not found")
		case "docker tag 'nginx:alpine' 'nginx:copy'":
			return "", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerTag().SetSource("nginx:alpine").SetTarget("nginx:copy")
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if !result.Changed {
		t.Error("expected tag creation to report a change")
	}
	if !commandsContain(*commands, "docker tag 'nginx:alpine' 'nginx:copy'") {
		t.Error("expected docker tag command")
	}
}

func TestDockerImportBuildsExpectedCommand(t *testing.T) {
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "test -f '/tmp/rootfs.tar'":
			return "", nil
		case cmd.Command == "docker image inspect 'app:v1' >/dev/null 2>&1":
			return "", errors.New("not found")
		case strings.HasPrefix(cmd.Command, "docker import "):
			return "sha256:abc", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerImport().
		SetTarball("/tmp/rootfs.tar").
		SetImage("app:v1").
		SetChanges(`CMD ["/server"],ENV A=B`).
		SetPlatform("linux/amd64")
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if !result.Changed {
		t.Error("expected import to report a change")
	}
	expected := `docker import --platform 'linux/amd64' --change 'CMD ["/server"]' --change 'ENV A=B' '/tmp/rootfs.tar' 'app:v1'`
	if !commandsContain(*commands, expected) {
		t.Errorf("expected import command %q in %#v", expected, *commands)
	}
}

func TestDockerLoadUsesArchiveManifestForIdempotency(t *testing.T) {
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "test -f '/tmp/images.tar'":
			return "", nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' manifest.json":
			return `[{"RepoTags":["app:v1"]}]`, nil
		case cmd.Command == "docker image inspect 'app:v1' >/dev/null 2>&1":
			return "", errors.New("not found")
		case strings.HasPrefix(cmd.Command, "docker load "):
			return "Loaded image: app:v1", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerLoad().SetTarball("/tmp/images.tar")
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if !result.Changed {
		t.Error("expected load to report a change for a missing image")
	}
	if !commandsContain(*commands, "docker load -i '/tmp/images.tar'") {
		t.Error("expected docker load command")
	}
}

func TestDockerStopUsesConfiguredTimeoutAndSignal(t *testing.T) {
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker ps --format '{{.Names}}'":
			return "app\n", nil
		case strings.HasPrefix(cmd.Command, "docker stop "):
			return "app", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerStop().SetName("app").SetTimeoutSeconds(20).SetSignal("SIGTERM")
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if !result.Changed {
		t.Error("expected stop to report a change")
	}
	expected := `docker stop --time '20' --signal 'SIGTERM' 'app'`
	if !commandsContain(*commands, expected) {
		t.Errorf("expected stop command %q in %#v", expected, *commands)
	}
}

func TestDockerExecUsesInteractiveStdinAndEscapesCommand(t *testing.T) {
	var execCommand string
	var stdin string
	mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker ps --format '{{.Names}}'":
			return "app\n", nil
		case strings.HasPrefix(cmd.Command, "docker exec "):
			execCommand = cmd.Command
			stdin = cmd.Stdin
			return "ok", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerExec().
		SetName("app").
		SetCommand("sh").
		SetCommandArgs(`-c "echo hello && echo world"`).
		SetStdin("input-data")
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if !result.Changed {
		t.Error("non-idempotent exec must report a change")
	}
	if stdin != "input-data" {
		t.Errorf("expected stdin to be propagated, got %q", stdin)
	}
	expected := `docker exec --interactive 'app' 'sh' '-c' 'echo hello && echo world'`
	if execCommand != expected {
		t.Errorf("expected exec command %q, got %q", expected, execCommand)
	}
}

func TestReadOnlySkillsReturnOutputUnchanged(t *testing.T) {
	mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch cmd.Command {
		case "docker info >/dev/null 2>&1":
			return "", nil
		case "docker ps":
			return "CONTAINER ID\tIMAGE\n", nil
		case "docker images":
			return "REPOSITORY\tTAG\n", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	for _, skill := range []types.RunnableInterface{NewDockerPs(), NewDockerImages()} {
		skill.SetNodeConfig(dockerTestConfig())
		needsChange, err := skill.Check()
		if err != nil || needsChange {
			t.Errorf("read-only Check should return (false, nil), got (%t, %v)", needsChange, err)
		}
		result := skill.Run()
		if result.Error != nil {
			t.Fatalf("unexpected error: %v", result.Error)
		}
		if result.Changed {
			t.Error("read-only skill must never report changes")
		}
		if result.Details["output"] == "" {
			t.Error("expected output in details")
		}
	}
}

func TestNonIdempotentSkillsAlwaysNeedChange(t *testing.T) {
	for _, skill := range []types.RunnableInterface{
		NewDockerRestart().SetName("app"),
		NewDockerExec().SetName("app").SetCommand("true"),
	} {
		needsChange, err := skill.Check()
		if err != nil {
			t.Fatalf("unexpected Check error: %v", err)
		}
		if !needsChange {
			t.Errorf("%s should always need change", skill.GetID())
		}
	}
}

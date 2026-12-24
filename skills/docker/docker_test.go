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
		case "docker image inspect --format '{{.Id}}' 'nginx:alpine'":
			return "sha256:source\n", nil
		case "docker image inspect --format '{{.Id}}' 'nginx:copy'":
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
	configID := strings.Repeat("a", 64)
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "test -f '/tmp/images.tar'":
			return "", nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'manifest.json'":
			return fmt.Sprintf(`[{"Config":"%s.json","RepoTags":["app:v1"]}]`, configID), nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s.json'", configID):
			return `{"os":"linux","architecture":"amd64"}`, nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'index.json'":
			return "", errors.New("old archive without OCI index")
		case cmd.Command == "docker image inspect 'app:v1'":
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

func dockerTestImageID(hexDigit string) string {
	return "sha256:" + strings.Repeat(hexDigit, 64)
}

func dockerTestBlobPath(imageID string) string {
	return "blobs/sha256/" + strings.TrimPrefix(imageID, "sha256:")
}

func TestDockerRunForcePreparesImageBeforeRemovingContainer(t *testing.T) {
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch cmd.Command {
		case "docker info >/dev/null 2>&1":
			return "", nil
		case "docker image inspect 'app:v2' >/dev/null 2>&1":
			return "", errors.New("not found")
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerRun().SetName("app").SetImage("app:v2").SetForce(true).SetPull(PullNever)
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error == nil {
		t.Fatal("expected missing image to fail forced recreation")
	}
	for _, command := range *commands {
		if strings.HasPrefix(command, "docker stop ") || strings.HasPrefix(command, "docker rm ") {
			t.Fatalf("image preparation failure must not stop or remove the old container; commands: %#v", *commands)
		}
	}
}

func TestDockerRunWaitRechecksAlreadyRunningContainerHealth(t *testing.T) {
	mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker ps --format '{{.Names}}'":
			return "app\n", nil
		case strings.HasPrefix(cmd.Command, "docker inspect --format"):
			return "unhealthy\n", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerRun().SetName("app").SetImage("app:v1").SetWait(true).SetWaitTimeout(1)
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error == nil {
		t.Fatal("expected an unhealthy running container to fail the wait")
	}
	if result.Changed {
		t.Error("rechecking health without mutation must not report a change")
	}
}

func TestDockerPullRepullsWhenPlatformDiffers(t *testing.T) {
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker image inspect 'alpine:latest' >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker image inspect 'alpine:latest'":
			return `[{"Os":"linux","Architecture":"amd64"}]`, nil
		case cmd.Command == "docker pull --platform 'linux/arm64' 'alpine:latest'":
			return "pulled", nil
		case strings.HasPrefix(cmd.Command, "docker image inspect --format '{{json .RepoDigests}}'"):
			return `null`, nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerPull().SetImage("alpine:latest").SetPlatform("linux/arm64")
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if !result.Changed {
		t.Error("expected a platform mismatch to pull the requested variant")
	}
	if !commandsContain(*commands, "docker pull --platform 'linux/arm64' 'alpine:latest'") {
		t.Errorf("expected platform-specific pull in %#v", *commands)
	}
}

func TestDockerTagReplacesTargetPointingToDifferentImage(t *testing.T) {
	sourceID := dockerTestImageID("a")
	targetID := dockerTestImageID("b")
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker image inspect --format '{{.Id}}' 'nginx:alpine'":
			return sourceID + "\n", nil
		case cmd.Command == "docker image inspect --format '{{.Id}}' 'nginx:copy'":
			return targetID + "\n", nil
		case cmd.Command == "docker tag 'nginx:alpine' 'nginx:copy'":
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
		t.Error("expected a target pointing to another image to be retagged")
	}
	if !commandsContain(*commands, "docker tag 'nginx:alpine' 'nginx:copy'") {
		t.Errorf("expected docker tag command in %#v", *commands)
	}
}

func dockerLoadIdentityTestConfig(t *testing.T, tagID string) (*[]string, types.Result) {
	t.Helper()
	configID := strings.Repeat("a", 64)
	manifest := fmt.Sprintf(`[{"Config":"%s.json","RepoTags":["app:v1"]}]`, configID)
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "test -f '/tmp/images.tar'":
			return "", nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'manifest.json'":
			return manifest, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s.json'", configID):
			return `{"os":"linux","architecture":"amd64"}`, nil
		case cmd.Command == "docker image inspect 'app:v1'":
			return fmt.Sprintf(`[{"Id":"%s"}]`, tagID), nil
		case strings.HasPrefix(cmd.Command, "docker load "):
			return "Loaded image: app:v1", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerLoad().SetTarball("/tmp/images.tar")
	skill.SetNodeConfig(dockerTestConfig())
	return commands, skill.Run()
}

func TestDockerLoadSkipsWhenArchiveIdentityAndTagsMatch(t *testing.T) {
	imageID := dockerTestImageID("a")
	commands, result := dockerLoadIdentityTestConfig(t, imageID)
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if result.Changed {
		t.Error("expected exact archive image identity to be unchanged")
	}
	if commandsContain(*commands, "docker load ") {
		t.Errorf("docker load must not execute when identities match: %#v", *commands)
	}
}

func TestDockerLoadReloadsWhenTagPointsToDifferentImage(t *testing.T) {
	otherID := dockerTestImageID("b")
	commands, result := dockerLoadIdentityTestConfig(t, otherID)
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if !result.Changed {
		t.Error("expected a reused tag pointing to another image to be reloaded")
	}
	if !commandsContain(*commands, "docker load -i '/tmp/images.tar'") {
		t.Errorf("expected docker load command in %#v", *commands)
	}
}

func TestReadArchiveMemberTerminatesTarOptionParsing(t *testing.T) {
	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		return "{}", nil
	})

	member := "--checkpoint-action=exec=sh"
	_, err := readArchiveMember(dockerTestConfig(), "/tmp/images.tar", member, "Read test member")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "tar -xOf '/tmp/images.tar' -- '--checkpoint-action=exec=sh'"
	if len(*commands) != 1 || (*commands)[0] != expected {
		t.Errorf("expected command %q, got %#v", expected, *commands)
	}
}

func TestDockerLoadSkipsWhenContainerdManifestAlreadyInMultiplatformTag(t *testing.T) {
	configHex := strings.Repeat("c", 64)
	targetID := dockerTestImageID("a")
	manifestID := dockerTestImageID("d")
	existingTargetID := dockerTestImageID("e")
	legacyManifest := fmt.Sprintf(`[{"Config":"blobs/sha256/%s","RepoTags":["app:v1"],"Layers":[]}]`, configHex)
	indexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.index.v1+json","digest":%q,"annotations":{"io.containerd.image.name":"docker.io/library/app:v1"}},{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"annotations":{"io.containerd.manifest.subject":%q}}]}`, targetID, dockerTestImageID("f"), manifestID)
	nestedIndexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"amd64"}},{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"arm64"}}]}`, manifestID, dockerTestImageID("2"))
	targetBlob := "blobs/sha256/" + strings.TrimPrefix(targetID, "sha256:")
	manifestBlob := "blobs/sha256/" + strings.TrimPrefix(manifestID, "sha256:")
	members := "manifest.json\nindex.json\n" + targetBlob + "\n" + manifestBlob + "\n" + "blobs/sha256/" + configHex + "\n"

	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "test -f '/tmp/images.tar'":
			return "", nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'manifest.json'":
			return legacyManifest, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- 'blobs/sha256/%s'", configHex):
			return `{"os":"linux","architecture":"amd64"}`, nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'index.json'":
			return indexJSON, nil
		case cmd.Command == "tar -tf '/tmp/images.tar'":
			return members, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", targetBlob):
			return nestedIndexJSON, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", manifestBlob):
			return fmt.Sprintf(`{"config":{"digest":"sha256:%s"}}`, configHex), nil
		case cmd.Command == "docker image inspect 'docker.io/library/app:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, existingTargetID, existingTargetID), nil
		case cmd.Command == "docker image inspect --platform 'linux/amd64' 'docker.io/library/app:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, manifestID, manifestID), nil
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
	if result.Changed {
		t.Error("expected existing platform manifest inside a multi-platform tag to be unchanged")
	}
	if commandsContain(*commands, "docker load ") {
		t.Errorf("docker load must not narrow a multi-platform tag containing the archive manifest: %#v", *commands)
	}
}

func TestDockerLoadReloadsWhenIndexMatchesButRequestedPlatformIsMissing(t *testing.T) {
	amd64ConfigHex := strings.Repeat("c", 64)
	arm64ConfigHex := strings.Repeat("d", 64)
	targetID := dockerTestImageID("a")
	amd64ManifestID := dockerTestImageID("1")
	arm64ManifestID := dockerTestImageID("2")
	legacyManifest := fmt.Sprintf(`[{"Config":"blobs/sha256/%s","RepoTags":["app:v1"],"Layers":[]}]`, amd64ConfigHex)
	indexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.index.v1+json","digest":%q,"annotations":{"io.containerd.image.name":"docker.io/library/app:v1"}}]}`, targetID)
	nestedIndexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"amd64"}},{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"arm64","variant":"v8"}}]}`, amd64ManifestID, arm64ManifestID)
	targetBlob := "blobs/sha256/" + strings.TrimPrefix(targetID, "sha256:")
	amd64Blob := "blobs/sha256/" + strings.TrimPrefix(amd64ManifestID, "sha256:")
	arm64Blob := "blobs/sha256/" + strings.TrimPrefix(arm64ManifestID, "sha256:")
	members := "manifest.json\nindex.json\n" + targetBlob + "\n" + amd64Blob + "\n" + arm64Blob + "\n" + "blobs/sha256/" + amd64ConfigHex + "\n" + "blobs/sha256/" + arm64ConfigHex + "\n"

	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "test -f '/tmp/images.tar'":
			return "", nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'manifest.json'":
			return legacyManifest, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- 'blobs/sha256/%s'", amd64ConfigHex):
			return `{"os":"linux","architecture":"amd64"}`, nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'index.json'":
			return indexJSON, nil
		case cmd.Command == "tar -tf '/tmp/images.tar'":
			return members, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", targetBlob):
			return nestedIndexJSON, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", amd64Blob):
			return fmt.Sprintf(`{"config":{"digest":"sha256:%s"}}`, amd64ConfigHex), nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", arm64Blob):
			return fmt.Sprintf(`{"config":{"digest":"sha256:%s"}}`, arm64ConfigHex), nil
		case cmd.Command == "docker image inspect 'docker.io/library/app:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, targetID, targetID), nil
		case cmd.Command == "docker image inspect --platform 'linux/arm64/v8' 'docker.io/library/app:v1'":
			return "", fmt.Errorf("platform not present")
		case strings.HasPrefix(cmd.Command, "docker load "):
			return "Loaded image: app:v1", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerLoad().SetTarball("/tmp/images.tar").SetPlatform("linux/arm64/v8")
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if !result.Changed {
		t.Error("expected load when the requested platform is missing despite a matching index")
	}
	expected := "docker load -i '/tmp/images.tar' --platform 'linux/arm64/v8'"
	if !commandsContain(*commands, expected) {
		t.Errorf("expected platform load command %q in %#v", expected, *commands)
	}
}

func TestDockerLoadChecksUntaggedImagesInMixedArchive(t *testing.T) {
	taggedConfigHex := strings.Repeat("c", 64)
	untaggedConfigHex := strings.Repeat("d", 64)
	taggedTargetID := dockerTestImageID("a")
	untaggedTargetID := dockerTestImageID("b")
	taggedManifestID := dockerTestImageID("1")
	untaggedManifestID := untaggedTargetID
	taggedConfigID := "sha256:" + taggedConfigHex
	untaggedConfigID := "sha256:" + untaggedConfigHex
	legacyManifest := fmt.Sprintf(`[{"Config":"blobs/sha256/%s","RepoTags":["app:v1"],"Layers":[]},{"Config":"blobs/sha256/%s","RepoTags":null,"Layers":[]}]`, taggedConfigHex, untaggedConfigHex)
	indexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.index.v1+json","digest":%q,"annotations":{"io.containerd.image.name":"docker.io/library/app:v1"}},{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q}]}`, taggedTargetID, untaggedTargetID)
	taggedNestedJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"amd64"}}]}`, taggedManifestID)
	taggedTargetBlob := "blobs/sha256/" + strings.TrimPrefix(taggedTargetID, "sha256:")
	untaggedTargetBlob := "blobs/sha256/" + strings.TrimPrefix(untaggedTargetID, "sha256:")
	taggedManifestBlob := "blobs/sha256/" + strings.TrimPrefix(taggedManifestID, "sha256:")
	untaggedManifestBlob := "blobs/sha256/" + strings.TrimPrefix(untaggedManifestID, "sha256:")
	members := "manifest.json\nindex.json\n" + taggedTargetBlob + "\n" + untaggedTargetBlob + "\n" + taggedManifestBlob + "\n" + untaggedManifestBlob + "\n" + "blobs/sha256/" + taggedConfigHex + "\n" + "blobs/sha256/" + untaggedConfigHex + "\n"

	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "test -f '/tmp/images.tar'":
			return "", nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'manifest.json'":
			return legacyManifest, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- 'blobs/sha256/%s'", taggedConfigHex):
			return `{"os":"linux","architecture":"amd64"}`, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- 'blobs/sha256/%s'", untaggedConfigHex):
			return `{"os":"linux","architecture":"amd64"}`, nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'index.json'":
			return indexJSON, nil
		case cmd.Command == "tar -tf '/tmp/images.tar'":
			return members, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", taggedTargetBlob):
			return taggedNestedJSON, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", taggedManifestBlob):
			return fmt.Sprintf(`{"config":{"digest":%q}}`, taggedConfigID), nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", untaggedManifestBlob):
			return fmt.Sprintf(`{"config":{"digest":%q}}`, untaggedConfigID), nil
		case cmd.Command == "docker image inspect 'docker.io/library/app:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, taggedTargetID, taggedTargetID), nil
		case cmd.Command == "docker image inspect --platform 'linux/amd64' 'docker.io/library/app:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, taggedManifestID, taggedManifestID), nil
		case cmd.Command == fmt.Sprintf("docker image inspect '%s'", untaggedTargetID):
			return "", fmt.Errorf("untagged target absent")
		case cmd.Command == fmt.Sprintf("docker image inspect '%s'", untaggedConfigID):
			return "", fmt.Errorf("untagged config absent")
		case strings.HasPrefix(cmd.Command, "docker load "):
			return "Loaded image", nil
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
		t.Error("expected load when a mixed archive's untagged image is missing")
	}
	if !commandsContain(*commands, "docker load -i '/tmp/images.tar'") {
		t.Errorf("expected docker load command in %#v", *commands)
	}
}

func TestDockerLoadExplicitPlatformChecksImageWithUnshippedAdvertisedVariant(t *testing.T) {
	webTargetID := dockerTestImageID("a")
	workerTargetID := dockerTestImageID("b")
	webAMD64ID := dockerTestImageID("1")
	webARM64ID := dockerTestImageID("2")
	workerAMD64ID := dockerTestImageID("3")
	workerARM64ID := dockerTestImageID("4")
	indexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.index.v1+json","digest":%q,"annotations":{"io.containerd.image.name":"docker.io/library/web:v1"}},{"mediaType":"application/vnd.oci.image.index.v1+json","digest":%q,"annotations":{"io.containerd.image.name":"docker.io/library/worker:v1"}}]}`, webTargetID, workerTargetID)
	webNestedJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"amd64"}},{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"arm64"}}]}`, webAMD64ID, webARM64ID)
	workerNestedJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"amd64"}},{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"arm64"}}]}`, workerAMD64ID, workerARM64ID)
	webTargetBlob := dockerTestBlobPath(webTargetID)
	workerTargetBlob := dockerTestBlobPath(workerTargetID)
	webAMD64Blob := dockerTestBlobPath(webAMD64ID)
	webARM64Blob := dockerTestBlobPath(webARM64ID)
	workerAMD64Blob := dockerTestBlobPath(workerAMD64ID)
	members := strings.Join([]string{"manifest.json", "index.json", webTargetBlob, workerTargetBlob, webAMD64Blob, webARM64Blob, workerAMD64Blob, dockerTestBlobPath(dockerTestImageID("c")), dockerTestBlobPath(dockerTestImageID("d")), dockerTestBlobPath(dockerTestImageID("e"))}, "\n") + "\n"

	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker info --format '{{.Driver}} {{json .DriverStatus}}'":
			return `overlayfs [["driver-type","io.containerd.snapshotter.v1"]]`, nil
		case cmd.Command == "test -f '/tmp/images.tar'":
			return "", nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'manifest.json'":
			return `[]`, nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'index.json'":
			return indexJSON, nil
		case cmd.Command == "tar -tf '/tmp/images.tar'":
			return members, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", webTargetBlob):
			return webNestedJSON, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", workerTargetBlob):
			return workerNestedJSON, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", webAMD64Blob):
			return fmt.Sprintf(`{"config":{"digest":%q}}`, dockerTestImageID("c")), nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", webARM64Blob):
			return fmt.Sprintf(`{"config":{"digest":%q}}`, dockerTestImageID("d")), nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", workerAMD64Blob):
			return fmt.Sprintf(`{"config":{"digest":%q}}`, dockerTestImageID("e")), nil
		case cmd.Command == "docker image inspect 'docker.io/library/web:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, webTargetID, webTargetID), nil
		case cmd.Command == "docker image inspect --platform 'linux/arm64' 'docker.io/library/web:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, webARM64ID, webARM64ID), nil
		case cmd.Command == "docker image inspect 'docker.io/library/worker:v1'":
			return "", fmt.Errorf("worker absent")
		case strings.HasPrefix(cmd.Command, "docker load "):
			return "Loaded image", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerLoad().SetTarball("/tmp/images.tar").SetPlatform("linux/arm64")
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if !result.Changed {
		t.Error("expected load when an advertised requested platform is not shipped for another archive image")
	}
	expected := "docker load -i '/tmp/images.tar' --platform 'linux/arm64'"
	if !commandsContain(*commands, expected) {
		t.Errorf("expected platform load command %q in %#v", expected, *commands)
	}
}

func TestLoadArchiveEntriesKeepsSharedCompatibilityTagsScoped(t *testing.T) {
	sharedConfigHex := strings.Repeat("c", 64)
	stableTargetID := dockerTestImageID("a")
	testTargetID := dockerTestImageID("b")
	sharedAMD64ID := dockerTestImageID("1")
	stableARM64ID := dockerTestImageID("2")
	testARM64ID := dockerTestImageID("3")
	legacyManifest := fmt.Sprintf(`[{"Config":"blobs/sha256/%s","RepoTags":["app:stable"],"Layers":[]},{"Config":"blobs/sha256/%s","RepoTags":["app:test"],"Layers":[]}]`, sharedConfigHex, sharedConfigHex)
	indexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.index.v1+json","digest":%q,"annotations":{"io.containerd.image.name":"docker.io/library/app:stable"}},{"mediaType":"application/vnd.oci.image.index.v1+json","digest":%q,"annotations":{"io.containerd.image.name":"docker.io/library/app:test"}}]}`, stableTargetID, testTargetID)
	stableNestedJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"amd64"}},{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"arm64"}}]}`, sharedAMD64ID, stableARM64ID)
	testNestedJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"amd64"}},{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"arm64"}}]}`, sharedAMD64ID, testARM64ID)
	stableTargetBlob := dockerTestBlobPath(stableTargetID)
	testTargetBlob := dockerTestBlobPath(testTargetID)
	sharedAMD64Blob := dockerTestBlobPath(sharedAMD64ID)
	stableARM64Blob := dockerTestBlobPath(stableARM64ID)
	testARM64Blob := dockerTestBlobPath(testARM64ID)
	members := strings.Join([]string{"manifest.json", "index.json", stableTargetBlob, testTargetBlob, sharedAMD64Blob, stableARM64Blob, testARM64Blob, "blobs/sha256/" + sharedConfigHex, dockerTestBlobPath(dockerTestImageID("4")), dockerTestBlobPath(dockerTestImageID("5"))}, "\n") + "\n"

	mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'manifest.json'":
			return legacyManifest, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- 'blobs/sha256/%s'", sharedConfigHex):
			return `{"os":"linux","architecture":"amd64"}`, nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'index.json'":
			return indexJSON, nil
		case cmd.Command == "tar -tf '/tmp/images.tar'":
			return members, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", stableTargetBlob):
			return stableNestedJSON, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", testTargetBlob):
			return testNestedJSON, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", sharedAMD64Blob):
			return fmt.Sprintf(`{"config":{"digest":"sha256:%s"}}`, sharedConfigHex), nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", stableARM64Blob):
			return fmt.Sprintf(`{"config":{"digest":%q}}`, dockerTestImageID("4")), nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", testARM64Blob):
			return fmt.Sprintf(`{"config":{"digest":%q}}`, dockerTestImageID("5")), nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	entries, err := loadArchiveEntries(dockerTestConfig(), "/tmp/images.tar", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected two OCI entries, got %#v", entries)
	}
	expectedTags := map[string]string{
		stableTargetID: "docker.io/library/app:stable",
		testTargetID:   "docker.io/library/app:test",
	}
	for _, entry := range entries {
		expectedTag := expectedTags[entry.TargetID]
		if expectedTag == "" {
			t.Fatalf("unexpected archive target %q", entry.TargetID)
		}
		if len(entry.RepoTags) != 1 || entry.RepoTags[0] != expectedTag {
			t.Errorf("expected tags for %s to be scoped to %q, got %#v", entry.TargetID, expectedTag, entry.RepoTags)
		}
	}
}

func TestDockerLoadUsesCompatibilityEntryOnClassicStore(t *testing.T) {
	configHex := strings.Repeat("c", 64)
	configID := "sha256:" + configHex
	legacyManifest := fmt.Sprintf(`[{"Config":"blobs/sha256/%s","RepoTags":["app:v1"],"Layers":[]}]`, configHex)

	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker info --format '{{.Driver}} {{json .DriverStatus}}'":
			return "overlay2 null", nil
		case cmd.Command == "test -f '/tmp/images.tar'":
			return "", nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'manifest.json'":
			return legacyManifest, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- 'blobs/sha256/%s'", configHex):
			return `{"os":"linux","architecture":"amd64"}`, nil
		case cmd.Command == "docker image inspect 'app:v1'":
			return fmt.Sprintf(`[{"Id":%q}]`, configID), nil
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
	if result.Changed {
		t.Error("expected classic store compatibility image to be unchanged")
	}
	if commandsContain(*commands, "docker load ") {
		t.Errorf("classic store must not repeatedly load an installed compatibility image: %#v", *commands)
	}
	if commandsContain(*commands, "tar -tf '/tmp/images.tar'") {
		t.Errorf("classic store check should not need OCI archive member inspection: %#v", *commands)
	}
}

func TestDockerLoadClassicPlatformChecksCompatibilityUntaggedImage(t *testing.T) {
	taggedConfigHex := strings.Repeat("c", 64)
	untaggedConfigHex := strings.Repeat("d", 64)
	taggedConfigID := "sha256:" + taggedConfigHex
	untaggedConfigID := "sha256:" + untaggedConfigHex
	taggedTargetID := dockerTestImageID("a")
	taggedManifestID := dockerTestImageID("1")
	legacyManifest := fmt.Sprintf(`[{"Config":"blobs/sha256/%s","RepoTags":["app:v1"],"Layers":[]},{"Config":"blobs/sha256/%s","RepoTags":null,"Layers":[]}]`, taggedConfigHex, untaggedConfigHex)
	indexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.index.v1+json","digest":%q,"annotations":{"io.containerd.image.name":"docker.io/library/app:v1"}}]}`, taggedTargetID)
	taggedNestedJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"amd64"}}]}`, taggedManifestID)
	taggedTargetBlob := dockerTestBlobPath(taggedTargetID)
	taggedManifestBlob := dockerTestBlobPath(taggedManifestID)
	members := strings.Join([]string{"manifest.json", "index.json", taggedTargetBlob, taggedManifestBlob, "blobs/sha256/" + taggedConfigHex}, "\n") + "\n"

	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker info --format '{{.Driver}} {{json .DriverStatus}}'":
			return "overlay2 null", nil
		case cmd.Command == "test -f '/tmp/images.tar'":
			return "", nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'manifest.json'":
			return legacyManifest, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- 'blobs/sha256/%s'", taggedConfigHex):
			return `{"os":"linux","architecture":"amd64"}`, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- 'blobs/sha256/%s'", untaggedConfigHex):
			return `{"os":"linux","architecture":"amd64"}`, nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'index.json'":
			return indexJSON, nil
		case cmd.Command == "tar -tf '/tmp/images.tar'":
			return members, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", taggedTargetBlob):
			return taggedNestedJSON, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", taggedManifestBlob):
			return fmt.Sprintf(`{"config":{"digest":%q}}`, taggedConfigID), nil
		case cmd.Command == "docker image inspect 'app:v1'":
			return fmt.Sprintf(`[{"Id":%q}]`, taggedConfigID), nil
		case cmd.Command == "docker image inspect 'docker.io/library/app:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, taggedTargetID, taggedTargetID), nil
		case cmd.Command == "docker image inspect --platform 'linux/amd64' 'docker.io/library/app:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, taggedManifestID, taggedManifestID), nil
		case cmd.Command == fmt.Sprintf("docker image inspect '%s'", untaggedConfigID):
			return "", fmt.Errorf("untagged config absent")
		case strings.HasPrefix(cmd.Command, "docker load "):
			return "Loaded image", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd.Command)
		}
	})

	skill := NewDockerLoad().SetTarball("/tmp/images.tar").SetPlatform("linux/amd64")
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if !result.Changed {
		t.Error("expected classic platform load when a compatibility-only untagged image is missing")
	}
	expected := "docker load -i '/tmp/images.tar' --platform 'linux/amd64'"
	if !commandsContain(*commands, expected) {
		t.Errorf("expected platform load command %q in %#v", expected, *commands)
	}
	if commandsContain(*commands, "tar -tf '/tmp/images.tar'") {
		t.Errorf("classic store must use compatibility entries instead of OCI index entries: %#v", *commands)
	}
}

func TestDockerLoadTraversesNestedIndexPlatforms(t *testing.T) {
	amd64ConfigHex := strings.Repeat("c", 64)
	arm64ConfigHex := strings.Repeat("d", 64)
	targetID := dockerTestImageID("a")
	childIndexID := dockerTestImageID("b")
	amd64ManifestID := dockerTestImageID("1")
	arm64ManifestID := dockerTestImageID("2")
	indexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.index.v1+json","digest":%q,"annotations":{"io.containerd.image.name":"docker.io/library/app:v1"}}]}`, targetID)
	targetIndexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"amd64"}},{"mediaType":"application/vnd.oci.image.index.v1+json","digest":%q}]}`, amd64ManifestID, childIndexID)
	childIndexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"arm64"}}]}`, arm64ManifestID)
	targetBlob := dockerTestBlobPath(targetID)
	childIndexBlob := dockerTestBlobPath(childIndexID)
	amd64Blob := dockerTestBlobPath(amd64ManifestID)
	arm64Blob := dockerTestBlobPath(arm64ManifestID)
	members := strings.Join([]string{"manifest.json", "index.json", targetBlob, childIndexBlob, amd64Blob, arm64Blob, "blobs/sha256/" + amd64ConfigHex, "blobs/sha256/" + arm64ConfigHex}, "\n") + "\n"

	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker info --format '{{.Driver}} {{json .DriverStatus}}'":
			return `overlayfs [["driver-type","io.containerd.snapshotter.v1"]]`, nil
		case cmd.Command == "test -f '/tmp/images.tar'":
			return "", nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'manifest.json'":
			return `[]`, nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'index.json'":
			return indexJSON, nil
		case cmd.Command == "tar -tf '/tmp/images.tar'":
			return members, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", targetBlob):
			return targetIndexJSON, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", childIndexBlob):
			return childIndexJSON, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", amd64Blob):
			return fmt.Sprintf(`{"config":{"digest":"sha256:%s"}}`, amd64ConfigHex), nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", arm64Blob):
			return fmt.Sprintf(`{"config":{"digest":"sha256:%s"}}`, arm64ConfigHex), nil
		case cmd.Command == "docker image inspect 'docker.io/library/app:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, targetID, targetID), nil
		case cmd.Command == "docker image inspect --platform 'linux/amd64' 'docker.io/library/app:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, amd64ManifestID, amd64ManifestID), nil
		case cmd.Command == "docker image inspect --platform 'linux/arm64' 'docker.io/library/app:v1'":
			return "", fmt.Errorf("arm64 content absent")
		case strings.HasPrefix(cmd.Command, "docker load "):
			return "Loaded image", nil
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
		t.Error("expected load when platform content below a nested index is missing")
	}
	if !commandsContain(*commands, "docker load -i '/tmp/images.tar'") {
		t.Errorf("expected docker load command in %#v", *commands)
	}
}

func TestDockerLoadReadsNestedLeafConfigPlatform(t *testing.T) {
	amd64ConfigHex := strings.Repeat("c", 64)
	arm64ConfigHex := strings.Repeat("d", 64)
	targetID := dockerTestImageID("a")
	childIndexID := dockerTestImageID("b")
	amd64ManifestID := dockerTestImageID("1")
	arm64ManifestID := dockerTestImageID("2")
	legacyManifest := fmt.Sprintf(`[{"Config":"blobs/sha256/%s","RepoTags":["app:v1"],"Layers":[]}]`, amd64ConfigHex)
	indexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.index.v1+json","digest":%q,"annotations":{"io.containerd.image.name":"docker.io/library/app:v1"}}]}`, targetID)
	targetIndexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q,"platform":{"os":"linux","architecture":"amd64"}},{"mediaType":"application/vnd.oci.image.index.v1+json","digest":%q}]}`, amd64ManifestID, childIndexID)
	childIndexJSON := fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":%q}]}`, arm64ManifestID)
	targetBlob := dockerTestBlobPath(targetID)
	childIndexBlob := dockerTestBlobPath(childIndexID)
	amd64Blob := dockerTestBlobPath(amd64ManifestID)
	arm64Blob := dockerTestBlobPath(arm64ManifestID)
	members := strings.Join([]string{"manifest.json", "index.json", targetBlob, childIndexBlob, amd64Blob, arm64Blob, "blobs/sha256/" + amd64ConfigHex, "blobs/sha256/" + arm64ConfigHex}, "\n") + "\n"

	commands := mockSSHRun(t, func(cmd types.Command) (string, error) {
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			return "", nil
		case cmd.Command == "docker info --format '{{.Driver}} {{json .DriverStatus}}'":
			return `overlayfs [["driver-type","io.containerd.snapshotter.v1"]]`, nil
		case cmd.Command == "test -f '/tmp/images.tar'":
			return "", nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'manifest.json'":
			return legacyManifest, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- 'blobs/sha256/%s'", amd64ConfigHex):
			return `{"os":"linux","architecture":"amd64"}`, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- 'blobs/sha256/%s'", arm64ConfigHex):
			return `{"os":"linux","architecture":"arm64"}`, nil
		case cmd.Command == "tar -xOf '/tmp/images.tar' -- 'index.json'":
			return indexJSON, nil
		case cmd.Command == "tar -tf '/tmp/images.tar'":
			return members, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", targetBlob):
			return targetIndexJSON, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", childIndexBlob):
			return childIndexJSON, nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", amd64Blob):
			return fmt.Sprintf(`{"config":{"digest":"sha256:%s"}}`, amd64ConfigHex), nil
		case cmd.Command == fmt.Sprintf("tar -xOf '/tmp/images.tar' -- '%s'", arm64Blob):
			return fmt.Sprintf(`{"config":{"digest":"sha256:%s"}}`, arm64ConfigHex), nil
		case cmd.Command == "docker image inspect 'docker.io/library/app:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, targetID, targetID), nil
		case cmd.Command == "docker image inspect --platform 'linux/amd64' 'docker.io/library/app:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, amd64ManifestID, amd64ManifestID), nil
		case cmd.Command == "docker image inspect --platform 'linux/arm64' 'docker.io/library/app:v1'":
			return fmt.Sprintf(`[{"Id":%q,"Descriptor":{"digest":%q}}]`, arm64ManifestID, arm64ManifestID), nil
		case strings.HasPrefix(cmd.Command, "docker load "):
			return "Loaded image", nil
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
	if result.Changed {
		t.Error("expected installed nested platforms to be unchanged when leaf platform comes from config")
	}
	if commandsContain(*commands, "docker load ") {
		t.Errorf("docker load must not repeat when nested config-described platforms are installed: %#v", *commands)
	}
}

func TestDockerInstallUsesPrivilegedSubstepsAndSingleModernRepository(t *testing.T) {
	commands := []string{}
	privilegeViolations := []string{}
	infoCalls := 0
	ssh.SetRunFunc(func(cfg types.NodeConfig, cmd types.Command) (string, error) {
		commands = append(commands, cmd.Command)
		if strings.Contains(cmd.Command, "apt-get") || strings.Contains(cmd.Command, "dpkg-query") || strings.Contains(cmd.Command, "systemctl") {
			if cfg.BecomeUser != "root" {
				privilegeViolations = append(privilegeViolations, cmd.Command)
			}
		}
		switch {
		case cmd.Command == "docker info >/dev/null 2>&1":
			infoCalls++
			if infoCalls == 1 {
				return "", errors.New("daemon unavailable")
			}
			return "", nil
		case strings.HasPrefix(cmd.Command, "dpkg-query "):
			return "", errors.New("package missing")
		default:
			return "", nil
		}
	})
	t.Cleanup(func() { ssh.SetRunFunc(nil) })

	skill := NewDockerInstall()
	skill.SetNodeConfig(dockerTestConfig())
	result := skill.Run()
	if result.Error != nil {
		t.Fatalf("unexpected error: %v", result.Error)
	}
	if len(privilegeViolations) > 0 {
		t.Errorf("apt/systemctl substeps did not request root: %#v", privilegeViolations)
	}
	if !commandsContain(commands, "docker.sources") {
		t.Errorf("expected deb822 docker.sources repository in %#v", commands)
	}
	if !commandsContain(commands, "Signed-By: /etc/apt/keyrings/docker.asc") {
		t.Errorf("expected Docker ascii-armored keyring in %#v", commands)
	}
	if !commandsContain(commands, "rm -f /etc/apt/sources.list.d/docker.list") {
		t.Errorf("expected legacy docker.list cleanup in %#v", commands)
	}
	if commandsContain(commands, "signed-by=/etc/apt/keyrings/docker.gpg") {
		t.Errorf("legacy conflicting repository format must not be written: %#v", commands)
	}
}

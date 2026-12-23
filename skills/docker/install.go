package docker

import (
	"fmt"
	"time"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/skills/apt"
	"github.com/dracory/ork/skills/systemctl"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// DockerInstall installs Docker Engine on Ubuntu and Debian using Docker's
// official apt repository. The skill is idempotent: Check probes `docker info`
// and Run skips installation when the daemon is already available.
//
// Args:
//   - add-docker-group: optional boolean or username. When true, the SSH login
//     user is added to the docker group; a non-boolean value is treated as an
//     explicit username.
type DockerInstall struct {
	*types.BaseSkill
}

// Compile-time assertion that DockerInstall implements types.RunnableInterface.
var _ types.RunnableInterface = (*DockerInstall)(nil)

// Check determines whether Docker needs to be installed or repaired.
func (d *DockerInstall) Check() (bool, error) {
	cfg := d.GetNodeConfig()
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would check if Docker is installed")
		return true, nil
	}
	return !dockerInstalled(cfg), nil
}

// Run installs Docker Engine via apt.
func (d *DockerInstall) Run() types.Result {
	cfg := d.GetNodeConfig()

	needsChange, err := d.Check()
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to check Docker installation", Error: err}
	}
	if !needsChange {
		return types.Result{Changed: false, Message: "Docker already installed and daemon running"}
	}

	// Apt and service operations need root even when the node itself has no
	// node-wide escalation configured. ssh.Run skips the sudo wrapper when the
	// effective SSH login is already root.
	privilegedCfg := cfg
	privilegedCfg.BecomeUser = "root"

	prereqResult := types.RunSub(apt.NewPkgInstall().SetPackages(
		"ca-certificates",
		"curl",
	), privilegedCfg)
	if prereqResult.Error != nil {
		return types.Result{Changed: false, Message: "Failed to install Docker repository prerequisites", Error: prereqResult.Error}
	}

	commands := []types.Command{
		dockerCommand("install -m 0755 -d /etc/apt/keyrings", "Create Docker apt keyring directory"),
		rootShellCommand(`. /etc/os-release && curl -fsSL "https://download.docker.com/linux/${ID}/gpg" -o /etc/apt/keyrings/docker.asc`, "Add Docker GPG key"),
		dockerCommand("chmod a+r /etc/apt/keyrings/docker.asc", "Make Docker GPG key readable by apt"),
		rootShellCommand(`. /etc/os-release && tmp=$(mktemp) && printf 'Types: deb\nURIs: https://download.docker.com/linux/%s\nSuites: %s\nComponents: stable\nArchitectures: %s\nSigned-By: /etc/apt/keyrings/docker.asc\n' "$ID" "${UBUNTU_CODENAME:-$VERSION_CODENAME}" "$(dpkg --print-architecture)" > "$tmp" && chmod 0644 "$tmp" && mv "$tmp" /etc/apt/sources.list.d/docker.sources && rm -f /etc/apt/sources.list.d/docker.list`, "Add Docker apt repository"),
	}

	for _, cmd := range commands {
		if cfg.IsDryRunMode {
			cfg.GetLoggerOrDefault().Info("dry-run: would run command", "cmd", cmd.Command)
			continue
		}
		output, err := ssh.Run(cfg, cmd)
		if err != nil {
			return types.Result{
				Changed: false,
				Message: "Failed to configure Docker apt repository",
				Error:   fmt.Errorf("%s failed: %w\nOutput: %s", cmd.Description, err, output),
			}
		}
	}

	updateResult := types.RunSub(apt.NewPkgUpdate(), privilegedCfg)
	if updateResult.Error != nil {
		return types.Result{Changed: false, Message: "Failed to update apt cache after adding Docker repository", Error: updateResult.Error}
	}

	installResult := types.RunSub(apt.NewPkgInstall().SetPackages(
		"docker-ce",
		"docker-ce-cli",
		"containerd.io",
		"docker-buildx-plugin",
		"docker-compose-plugin",
	), privilegedCfg)
	if installResult.Error != nil {
		return types.Result{Changed: false, Message: "Failed to install Docker Engine packages", Error: installResult.Error}
	}

	enableResult := types.RunSub(systemctl.NewEnable().SetService("docker").SetStart(true), privilegedCfg)
	if enableResult.Error != nil {
		return types.Result{Changed: false, Message: "Failed to enable and start Docker service", Error: enableResult.Error}
	}

	if groupUser := d.dockerGroupUser(cfg); groupUser != "" {
		cmd := dockerCommand(
			fmt.Sprintf("usermod -aG docker %s", skills.ShellEscapeArg(groupUser)),
			"Add user to docker group: "+groupUser,
		)
		if cfg.IsDryRunMode {
			cfg.GetLoggerOrDefault().Info("dry-run: would run command", "cmd", cmd.Command)
		} else if output, err := ssh.Run(cfg, cmd); err != nil {
			return types.Result{
				Changed: true,
				Message: "Docker installed but failed to add user to docker group",
				Error:   fmt.Errorf("failed to add %s to docker group: %w\nOutput: %s", groupUser, err, output),
			}
		}
	}

	if !cfg.IsDryRunMode && !dockerInstalled(cfg) {
		return types.Result{
			Changed: true,
			Message: "Docker packages installed but daemon is not available",
			Error:   fmt.Errorf("docker info failed after installation"),
		}
	}

	return types.Result{Changed: true, Message: "Docker installed successfully"}
}

// dockerGroupUser resolves the user to add to the docker group.
func (d *DockerInstall) dockerGroupUser(cfg types.NodeConfig) string {
	value := d.GetArg(ArgAddDockerGroup)
	if value == "" || value == "false" || value == "0" || value == "no" {
		return ""
	}
	if !isTrue(value) {
		return value
	}
	if cfg.SSHLogin != "" && cfg.SSHLogin != "root" {
		return cfg.SSHLogin
	}
	if cfg.RootUser != "" && cfg.RootUser != "root" {
		return cfg.RootUser
	}
	return ""
}

// SetArgs sets the arguments for Docker installation.
func (d *DockerInstall) SetArgs(args map[string]string) types.RunnableInterface {
	d.BaseSkill.SetArgs(args)
	return d
}

// SetArg sets a single argument for Docker installation.
func (d *DockerInstall) SetArg(key, value string) types.RunnableInterface {
	d.BaseSkill.SetArg(key, value)
	return d
}

// SetAddDockerGroup controls adding the SSH user to the docker group.
func (d *DockerInstall) SetAddDockerGroup(enabled bool) *DockerInstall {
	d.BaseSkill.SetArg(ArgAddDockerGroup, fmt.Sprintf("%t", enabled))
	return d
}

// SetDockerGroupUser sets an explicit user to add to the docker group.
func (d *DockerInstall) SetDockerGroupUser(username string) *DockerInstall {
	d.BaseSkill.SetArg(ArgAddDockerGroup, username)
	return d
}

// SetID sets the skill ID.
func (d *DockerInstall) SetID(id string) types.RunnableInterface {
	d.BaseSkill.SetID(id)
	return d
}

// SetDescription sets the skill description.
func (d *DockerInstall) SetDescription(description string) types.RunnableInterface {
	d.BaseSkill.SetDescription(description)
	return d
}

// SetTimeout sets the skill timeout.
func (d *DockerInstall) SetTimeout(timeout time.Duration) types.RunnableInterface {
	d.BaseSkill.SetTimeout(timeout)
	return d
}

// WithNodeConfig sets the node config and returns DockerInstall for chaining.
func (d *DockerInstall) WithNodeConfig(cfg types.NodeConfig) *DockerInstall {
	d.BaseSkill.SetNodeConfig(cfg)
	return d
}

// NewDockerInstall creates a new docker-install skill.
func NewDockerInstall() *DockerInstall {
	pb := types.NewBaseSkill()
	pb.SetID(skills.IDDockerInstall)
	pb.SetDescription("Install Docker Engine via apt from the official Docker repository")
	return &DockerInstall{BaseSkill: pb}
}

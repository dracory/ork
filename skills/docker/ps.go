package docker

import (
	"strings"
	"time"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// DockerPs lists Docker containers. It is read-only and never reports a change.
type DockerPs struct {
	*types.BaseSkill
}

// Compile-time assertion that DockerPs implements types.RunnableInterface.
var _ types.RunnableInterface = (*DockerPs)(nil)

// Check always returns false because listing containers is read-only.
func (d *DockerPs) Check() (bool, error) {
	return false, nil
}

// Run lists containers and returns the command output.
func (d *DockerPs) Run() types.Result {
	cfg := d.GetNodeConfig()
	parts := []string{"docker", "ps"}
	if isTrue(d.GetArg(ArgAll)) {
		parts = append(parts, "-a")
	}
	if isTrue(d.GetArg(ArgQuiet)) {
		parts = append(parts, "-q")
	}
	if format := d.GetArg(ArgFormat); format != "" {
		parts = append(parts, "--format", skills.ShellEscapeArg(format))
	}
	cmd := dockerCommand(strings.Join(parts, " "), "List Docker containers")

	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would list containers", "cmd", cmd.Command)
		return types.Result{Changed: false, Message: "Would list containers"}
	}
	if err := requireDocker(cfg); err != nil {
		return types.Result{Changed: false, Message: "Docker is unavailable", Error: err}
	}

	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to list containers", Error: err}
	}
	return types.Result{
		Changed: false,
		Message: output,
		Details: map[string]string{"output": output},
	}
}

// SetArgs sets the ps arguments.
func (d *DockerPs) SetArgs(args map[string]string) types.RunnableInterface {
	d.BaseSkill.SetArgs(args)
	return d
}

// SetArg sets a single ps argument.
func (d *DockerPs) SetArg(key, value string) types.RunnableInterface {
	d.BaseSkill.SetArg(key, value)
	return d
}

// SetAll controls whether stopped containers are included.
func (d *DockerPs) SetAll(all bool) *DockerPs {
	d.BaseSkill.SetArg(ArgAll, boolString(all))
	return d
}

// SetQuiet controls quiet output.
func (d *DockerPs) SetQuiet(quiet bool) *DockerPs {
	d.BaseSkill.SetArg(ArgQuiet, boolString(quiet))
	return d
}

// SetFormat sets the Docker output format.
func (d *DockerPs) SetFormat(format string) *DockerPs {
	d.BaseSkill.SetArg(ArgFormat, format)
	return d
}

// SetID sets the skill ID.
func (d *DockerPs) SetID(id string) types.RunnableInterface {
	d.BaseSkill.SetID(id)
	return d
}

// SetDescription sets the skill description.
func (d *DockerPs) SetDescription(description string) types.RunnableInterface {
	d.BaseSkill.SetDescription(description)
	return d
}

// SetTimeout sets the skill timeout.
func (d *DockerPs) SetTimeout(timeout time.Duration) types.RunnableInterface {
	d.BaseSkill.SetTimeout(timeout)
	return d
}

// WithNodeConfig sets the node config and returns DockerPs for chaining.
func (d *DockerPs) WithNodeConfig(cfg types.NodeConfig) *DockerPs {
	d.BaseSkill.SetNodeConfig(cfg)
	return d
}

// boolString formats a boolean for storage as an argument.
func boolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

// NewDockerPs creates a new docker-ps skill.
func NewDockerPs() *DockerPs {
	pb := types.NewBaseSkill()
	pb.SetID(skills.IDDockerPs)
	pb.SetDescription("List Docker containers (read-only)")
	return &DockerPs{BaseSkill: pb}
}

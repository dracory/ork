package docker

import (
	"fmt"
	"strings"
	"time"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// DockerRestart restarts a container. Restart is intentionally non-idempotent:
// Check always returns true and every successful Run reports a change.
type DockerRestart struct {
	*types.BaseSkill
}

// Compile-time assertion that DockerRestart implements types.RunnableInterface.
var _ types.RunnableInterface = (*DockerRestart)(nil)

// Check always returns true because restart is an explicit action.
func (d *DockerRestart) Check() (bool, error) {
	if d.GetArg(ArgName) == "" {
		return false, fmt.Errorf("no container name specified: set the %q argument", ArgName)
	}
	return true, nil
}

// Run restarts the container.
func (d *DockerRestart) Run() types.Result {
	name := d.GetArg(ArgName)
	if name == "" {
		return types.Result{Changed: false, Message: "No container name specified", Error: fmt.Errorf("no container name specified: set the %q argument", ArgName)}
	}
	cfg := d.GetNodeConfig()
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would restart container", "name", name)
		return types.Result{Changed: true, Message: "Would restart container: " + name}
	}
	if err := requireDocker(cfg); err != nil {
		return types.Result{Changed: false, Message: "Docker is unavailable", Error: err}
	}

	parts := []string{"docker", "restart"}
	if timeout := d.GetArg(ArgTimeout); timeout != "" {
		parts = append(parts, "--time", skills.ShellEscapeArg(timeout))
	}
	if signal := d.GetArg(ArgSignal); signal != "" {
		parts = append(parts, "--signal", skills.ShellEscapeArg(signal))
	}
	parts = append(parts, skills.ShellEscapeArg(name))
	cmd := dockerCommand(strings.Join(parts, " "), "Restart container: "+name)

	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to restart container: " + name, Error: fmt.Errorf("docker restart %s failed: %w\nOutput: %s", name, err, output)}
	}
	return types.Result{
		Changed: true,
		Message: "Container restarted: " + name,
		Details: map[string]string{"name": name, "output": strings.TrimSpace(output)},
	}
}

// SetArgs sets the restart arguments.
func (d *DockerRestart) SetArgs(args map[string]string) types.RunnableInterface {
	d.BaseSkill.SetArgs(args)
	return d
}

// SetArg sets a single restart argument.
func (d *DockerRestart) SetArg(key, value string) types.RunnableInterface {
	d.BaseSkill.SetArg(key, value)
	return d
}

// SetName sets the container name.
func (d *DockerRestart) SetName(name string) *DockerRestart {
	d.BaseSkill.SetArg(ArgName, name)
	return d
}

// SetTimeoutSeconds sets the graceful stop timeout in seconds.
func (d *DockerRestart) SetTimeoutSeconds(timeout int) *DockerRestart {
	d.BaseSkill.SetArg(ArgTimeout, fmt.Sprintf("%d", timeout))
	return d
}

// SetSignal sets the restart signal.
func (d *DockerRestart) SetSignal(signal string) *DockerRestart {
	d.BaseSkill.SetArg(ArgSignal, signal)
	return d
}

// SetID sets the skill ID.
func (d *DockerRestart) SetID(id string) types.RunnableInterface {
	d.BaseSkill.SetID(id)
	return d
}

// SetDescription sets the skill description.
func (d *DockerRestart) SetDescription(description string) types.RunnableInterface {
	d.BaseSkill.SetDescription(description)
	return d
}

// SetTimeout sets the skill timeout.
func (d *DockerRestart) SetTimeout(timeout time.Duration) types.RunnableInterface {
	d.BaseSkill.SetTimeout(timeout)
	return d
}

// WithNodeConfig sets the node config and returns DockerRestart for chaining.
func (d *DockerRestart) WithNodeConfig(cfg types.NodeConfig) *DockerRestart {
	d.BaseSkill.SetNodeConfig(cfg)
	return d
}

// NewDockerRestart creates a new docker-restart skill.
func NewDockerRestart() *DockerRestart {
	pb := types.NewBaseSkill()
	pb.SetID(skills.IDDockerRestart)
	pb.SetDescription("Restart a Docker container (non-idempotent)")
	return &DockerRestart{BaseSkill: pb}
}

package docker

import (
	"fmt"
	"strings"
	"time"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// DockerStop stops a running container. It is idempotent: an absent or
// already stopped container requires no change.
type DockerStop struct {
	*types.BaseSkill
}

// Compile-time assertion that DockerStop implements types.RunnableInterface.
var _ types.RunnableInterface = (*DockerStop)(nil)

// Check determines whether the container is running and needs to be stopped.
func (d *DockerStop) Check() (bool, error) {
	name := d.GetArg(ArgName)
	if name == "" {
		return false, fmt.Errorf("no container name specified: set the %q argument", ArgName)
	}
	cfg := d.GetNodeConfig()
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would check if container is running", "name", name)
		return true, nil
	}
	if err := requireDocker(cfg); err != nil {
		return false, err
	}
	return containerRunning(cfg, name), nil
}

// Run stops the container.
func (d *DockerStop) Run() types.Result {
	name := d.GetArg(ArgName)
	if name == "" {
		return types.Result{Changed: false, Message: "No container name specified", Error: fmt.Errorf("no container name specified: set the %q argument", ArgName)}
	}
	cfg := d.GetNodeConfig()
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would stop container", "name", name)
		return types.Result{Changed: true, Message: "Would stop container: " + name}
	}

	needsChange, err := d.Check()
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to check container state", Error: err}
	}
	if !needsChange {
		return types.Result{Changed: false, Message: "Container is not running: " + name}
	}
	return stopContainer(cfg, name, d.GetArg(ArgTimeout), d.GetArg(ArgSignal))
}

// stopContainer stops a container and returns a standardized result.
func stopContainer(cfg types.NodeConfig, name, timeout, signal string) types.Result {
	if timeout == "" {
		timeout = DefaultTimeout
	}
	parts := []string{"docker", "stop", "--time", skills.ShellEscapeArg(timeout)}
	if signal != "" {
		parts = append(parts, "--signal", skills.ShellEscapeArg(signal))
	}
	parts = append(parts, skills.ShellEscapeArg(name))
	cmd := dockerCommand(strings.Join(parts, " "), "Stop container: "+name)
	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to stop container: " + name, Error: fmt.Errorf("docker stop %s failed: %w\nOutput: %s", name, err, output)}
	}
	return types.Result{
		Changed: true,
		Message: "Container stopped: " + name,
		Details: map[string]string{"name": name, "output": strings.TrimSpace(output)},
	}
}

// SetArgs sets the stop arguments.
func (d *DockerStop) SetArgs(args map[string]string) types.RunnableInterface {
	d.BaseSkill.SetArgs(args)
	return d
}

// SetArg sets a single stop argument.
func (d *DockerStop) SetArg(key, value string) types.RunnableInterface {
	d.BaseSkill.SetArg(key, value)
	return d
}

// SetName sets the container name.
func (d *DockerStop) SetName(name string) *DockerStop {
	d.BaseSkill.SetArg(ArgName, name)
	return d
}

// SetTimeoutSeconds sets the graceful stop timeout in seconds.
func (d *DockerStop) SetTimeoutSeconds(timeout int) *DockerStop {
	d.BaseSkill.SetArg(ArgTimeout, fmt.Sprintf("%d", timeout))
	return d
}

// SetSignal sets the stop signal.
func (d *DockerStop) SetSignal(signal string) *DockerStop {
	d.BaseSkill.SetArg(ArgSignal, signal)
	return d
}

// SetID sets the skill ID.
func (d *DockerStop) SetID(id string) types.RunnableInterface {
	d.BaseSkill.SetID(id)
	return d
}

// SetDescription sets the skill description.
func (d *DockerStop) SetDescription(description string) types.RunnableInterface {
	d.BaseSkill.SetDescription(description)
	return d
}

// SetTimeout sets the skill timeout.
func (d *DockerStop) SetTimeout(timeout time.Duration) types.RunnableInterface {
	d.BaseSkill.SetTimeout(timeout)
	return d
}

// WithNodeConfig sets the node config and returns DockerStop for chaining.
func (d *DockerStop) WithNodeConfig(cfg types.NodeConfig) *DockerStop {
	d.BaseSkill.SetNodeConfig(cfg)
	return d
}

// NewDockerStop creates a new docker-stop skill.
func NewDockerStop() *DockerStop {
	pb := types.NewBaseSkill()
	pb.SetID(skills.IDDockerStop)
	pb.SetDescription("Stop a running Docker container")
	return &DockerStop{BaseSkill: pb}
}

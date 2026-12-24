package docker

import (
	"fmt"
	"strings"
	"time"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// DockerRm removes a container. It is idempotent: an absent container requires
// no change. With force=true, a running container is first stopped gracefully
// using the configured timeout.
type DockerRm struct {
	*types.BaseSkill
}

// Compile-time assertion that DockerRm implements types.RunnableInterface.
var _ types.RunnableInterface = (*DockerRm)(nil)

// Check determines whether the container exists and needs removal.
func (d *DockerRm) Check() (bool, error) {
	name := d.GetArg(ArgName)
	if name == "" {
		return false, fmt.Errorf("no container name specified: set the %q argument", ArgName)
	}
	cfg := d.GetNodeConfig()
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would check if container exists", "name", name)
		return true, nil
	}
	if err := requireDocker(cfg); err != nil {
		return false, err
	}
	return containerExists(cfg, name), nil
}

// Run removes the container.
func (d *DockerRm) Run() types.Result {
	name := d.GetArg(ArgName)
	if name == "" {
		return types.Result{Changed: false, Message: "No container name specified", Error: fmt.Errorf("no container name specified: set the %q argument", ArgName)}
	}
	cfg := d.GetNodeConfig()
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would remove container", "name", name)
		return types.Result{Changed: true, Message: "Would remove container: " + name}
	}

	needsChange, err := d.Check()
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to check container state", Error: err}
	}
	if !needsChange {
		return types.Result{Changed: false, Message: "Container absent: " + name}
	}

	if isTrue(d.GetArg(ArgForce)) && containerRunning(cfg, name) {
		if result := stopContainer(cfg, name, d.GetArg(ArgTimeout), d.GetArg(ArgSignal)); result.Error != nil {
			return result
		}
	}

	parts := []string{"docker", "rm"}
	if isTrue(d.GetArg(ArgForce)) {
		parts = append(parts, "--force")
	}
	parts = append(parts, skills.ShellEscapeArg(name))
	cmd := dockerCommand(strings.Join(parts, " "), "Remove container: "+name)
	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to remove container: " + name, Error: fmt.Errorf("docker rm %s failed: %w\nOutput: %s", name, err, output)}
	}
	return types.Result{
		Changed: true,
		Message: "Container removed: " + name,
		Details: map[string]string{"name": name, "output": strings.TrimSpace(output)},
	}
}

// SetArgs sets the remove arguments.
func (d *DockerRm) SetArgs(args map[string]string) types.RunnableInterface {
	d.BaseSkill.SetArgs(args)
	return d
}

// SetArg sets a single remove argument.
func (d *DockerRm) SetArg(key, value string) types.RunnableInterface {
	d.BaseSkill.SetArg(key, value)
	return d
}

// SetName sets the container name.
func (d *DockerRm) SetName(name string) *DockerRm {
	d.BaseSkill.SetArg(ArgName, name)
	return d
}

// SetForce controls removal of a running container.
func (d *DockerRm) SetForce(force bool) *DockerRm {
	d.BaseSkill.SetArg(ArgForce, fmt.Sprintf("%t", force))
	return d
}

// SetTimeoutSeconds sets the graceful stop timeout used with force.
func (d *DockerRm) SetTimeoutSeconds(timeout int) *DockerRm {
	d.BaseSkill.SetArg(ArgTimeout, fmt.Sprintf("%d", timeout))
	return d
}

// SetSignal sets the stop signal used with force.
func (d *DockerRm) SetSignal(signal string) *DockerRm {
	d.BaseSkill.SetArg(ArgSignal, signal)
	return d
}

// SetID sets the skill ID.
func (d *DockerRm) SetID(id string) types.RunnableInterface {
	d.BaseSkill.SetID(id)
	return d
}

// SetDescription sets the skill description.
func (d *DockerRm) SetDescription(description string) types.RunnableInterface {
	d.BaseSkill.SetDescription(description)
	return d
}

// SetTimeout sets the skill timeout.
func (d *DockerRm) SetTimeout(timeout time.Duration) types.RunnableInterface {
	d.BaseSkill.SetTimeout(timeout)
	return d
}

// WithNodeConfig sets the node config and returns DockerRm for chaining.
func (d *DockerRm) WithNodeConfig(cfg types.NodeConfig) *DockerRm {
	d.BaseSkill.SetNodeConfig(cfg)
	return d
}

// NewDockerRm creates a new docker-rm skill.
func NewDockerRm() *DockerRm {
	pb := types.NewBaseSkill()
	pb.SetID(skills.IDDockerRm)
	pb.SetDescription("Remove a Docker container")
	return &DockerRm{BaseSkill: pb}
}

package docker

import (
	"strings"
	"time"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// DockerImages lists local Docker images. It is read-only and never reports a change.
type DockerImages struct {
	*types.BaseSkill
}

// Compile-time assertion that DockerImages implements types.RunnableInterface.
var _ types.RunnableInterface = (*DockerImages)(nil)

// Check always returns false because listing images is read-only.
func (d *DockerImages) Check() (bool, error) {
	return false, nil
}

// Run lists images and returns the command output.
func (d *DockerImages) Run() types.Result {
	cfg := d.GetNodeConfig()
	parts := []string{"docker", "images"}
	if isTrue(d.GetArg(ArgAll)) {
		parts = append(parts, "-a")
	}
	if isTrue(d.GetArg(ArgQuiet)) {
		parts = append(parts, "-q")
	}
	if format := d.GetArg(ArgFormat); format != "" {
		parts = append(parts, "--format", skills.ShellEscapeArg(format))
	}
	cmd := dockerCommand(strings.Join(parts, " "), "List Docker images")

	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would list images", "cmd", cmd.Command)
		return types.Result{Changed: false, Message: "Would list images"}
	}
	if err := requireDocker(cfg); err != nil {
		return types.Result{Changed: false, Message: "Docker is unavailable", Error: err}
	}

	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to list images", Error: err}
	}
	return types.Result{
		Changed: false,
		Message: output,
		Details: map[string]string{"output": output},
	}
}

// SetArgs sets the image listing arguments.
func (d *DockerImages) SetArgs(args map[string]string) types.RunnableInterface {
	d.BaseSkill.SetArgs(args)
	return d
}

// SetArg sets a single image listing argument.
func (d *DockerImages) SetArg(key, value string) types.RunnableInterface {
	d.BaseSkill.SetArg(key, value)
	return d
}

// SetAll controls whether intermediate images are included.
func (d *DockerImages) SetAll(all bool) *DockerImages {
	d.BaseSkill.SetArg(ArgAll, boolString(all))
	return d
}

// SetQuiet controls quiet output.
func (d *DockerImages) SetQuiet(quiet bool) *DockerImages {
	d.BaseSkill.SetArg(ArgQuiet, boolString(quiet))
	return d
}

// SetFormat sets the Docker output format.
func (d *DockerImages) SetFormat(format string) *DockerImages {
	d.BaseSkill.SetArg(ArgFormat, format)
	return d
}

// SetID sets the skill ID.
func (d *DockerImages) SetID(id string) types.RunnableInterface {
	d.BaseSkill.SetID(id)
	return d
}

// SetDescription sets the skill description.
func (d *DockerImages) SetDescription(description string) types.RunnableInterface {
	d.BaseSkill.SetDescription(description)
	return d
}

// SetTimeout sets the skill timeout.
func (d *DockerImages) SetTimeout(timeout time.Duration) types.RunnableInterface {
	d.BaseSkill.SetTimeout(timeout)
	return d
}

// WithNodeConfig sets the node config and returns DockerImages for chaining.
func (d *DockerImages) WithNodeConfig(cfg types.NodeConfig) *DockerImages {
	d.BaseSkill.SetNodeConfig(cfg)
	return d
}

// NewDockerImages creates a new docker-images skill.
func NewDockerImages() *DockerImages {
	pb := types.NewBaseSkill()
	pb.SetID(skills.IDDockerImages)
	pb.SetDescription("List Docker images (read-only)")
	return &DockerImages{BaseSkill: pb}
}

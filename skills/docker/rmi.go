package docker

import (
	"fmt"
	"strings"
	"time"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// DockerRmi removes a local image. It is idempotent: an absent image requires
// no change.
type DockerRmi struct {
	*types.BaseSkill
}

// Compile-time assertion that DockerRmi implements types.RunnableInterface.
var _ types.RunnableInterface = (*DockerRmi)(nil)

// Check determines whether the image exists and needs removal.
func (d *DockerRmi) Check() (bool, error) {
	image := d.GetArg(ArgImage)
	if image == "" {
		return false, fmt.Errorf("no image specified: set the %q argument", ArgImage)
	}
	cfg := d.GetNodeConfig()
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would check if image exists", "image", image)
		return true, nil
	}
	if err := requireDocker(cfg); err != nil {
		return false, err
	}
	return imageExists(cfg, image), nil
}

// Run removes the image.
func (d *DockerRmi) Run() types.Result {
	image := d.GetArg(ArgImage)
	if image == "" {
		return types.Result{Changed: false, Message: "No image specified", Error: fmt.Errorf("no image specified: set the %q argument", ArgImage)}
	}
	cfg := d.GetNodeConfig()
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would remove image", "image", image)
		return types.Result{Changed: true, Message: "Would remove image: " + image}
	}

	needsChange, err := d.Check()
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to check image state", Error: err}
	}
	if !needsChange {
		return types.Result{Changed: false, Message: "Image absent: " + image}
	}

	parts := []string{"docker", "rmi"}
	if isTrue(d.GetArg(ArgForce)) {
		parts = append(parts, "--force")
	}
	parts = append(parts, skills.ShellEscapeArg(image))
	cmd := dockerCommand(strings.Join(parts, " "), "Remove image: "+image)
	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to remove image: " + image, Error: fmt.Errorf("docker rmi %s failed: %w\nOutput: %s", image, err, output)}
	}
	return types.Result{
		Changed: true,
		Message: "Image removed: " + image,
		Details: map[string]string{"image": image, "output": strings.TrimSpace(output)},
	}
}

// SetArgs sets the image removal arguments.
func (d *DockerRmi) SetArgs(args map[string]string) types.RunnableInterface {
	d.BaseSkill.SetArgs(args)
	return d
}

// SetArg sets a single image removal argument.
func (d *DockerRmi) SetArg(key, value string) types.RunnableInterface {
	d.BaseSkill.SetArg(key, value)
	return d
}

// SetImage sets the image reference.
func (d *DockerRmi) SetImage(image string) *DockerRmi {
	d.BaseSkill.SetArg(ArgImage, image)
	return d
}

// SetForce controls forced image removal.
func (d *DockerRmi) SetForce(force bool) *DockerRmi {
	d.BaseSkill.SetArg(ArgForce, fmt.Sprintf("%t", force))
	return d
}

// SetID sets the skill ID.
func (d *DockerRmi) SetID(id string) types.RunnableInterface {
	d.BaseSkill.SetID(id)
	return d
}

// SetDescription sets the skill description.
func (d *DockerRmi) SetDescription(description string) types.RunnableInterface {
	d.BaseSkill.SetDescription(description)
	return d
}

// SetTimeout sets the skill timeout.
func (d *DockerRmi) SetTimeout(timeout time.Duration) types.RunnableInterface {
	d.BaseSkill.SetTimeout(timeout)
	return d
}

// WithNodeConfig sets the node config and returns DockerRmi for chaining.
func (d *DockerRmi) WithNodeConfig(cfg types.NodeConfig) *DockerRmi {
	d.BaseSkill.SetNodeConfig(cfg)
	return d
}

// NewDockerRmi creates a new docker-rmi skill.
func NewDockerRmi() *DockerRmi {
	pb := types.NewBaseSkill()
	pb.SetID(skills.IDDockerRmi)
	pb.SetDescription("Remove a Docker image")
	return &DockerRmi{BaseSkill: pb}
}

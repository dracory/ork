package docker

import (
	"fmt"
	"strings"
	"time"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// DockerPull pulls an image from a registry. It is idempotent unless
// always-pull is enabled.
type DockerPull struct {
	*types.BaseSkill
}

// Compile-time assertion that DockerPull implements types.RunnableInterface.
var _ types.RunnableInterface = (*DockerPull)(nil)

// Check determines whether the image needs to be pulled.
func (d *DockerPull) Check() (bool, error) {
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
	if isTrue(d.GetArg(ArgAlwaysPull)) {
		return true, nil
	}
	return !imageExistsForPlatform(cfg, image, d.GetArg(ArgPlatform)), nil
}

// Run pulls the requested image.
func (d *DockerPull) Run() types.Result {
	image := d.GetArg(ArgImage)
	if image == "" {
		return types.Result{Changed: false, Message: "No image specified", Error: fmt.Errorf("no image specified: set the %q argument", ArgImage)}
	}

	cfg := d.GetNodeConfig()
	needsChange, err := d.Check()
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to check image state", Error: err}
	}
	if !needsChange {
		return types.Result{Changed: false, Message: "Image already present: " + image}
	}

	parts := []string{"docker", "pull"}
	if platform := d.GetArg(ArgPlatform); platform != "" {
		parts = append(parts, "--platform", skills.ShellEscapeArg(platform))
	}
	parts = append(parts, skills.ShellEscapeArg(image))
	cmd := dockerCommand(strings.Join(parts, " "), "Pull image: "+image)

	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would pull image", "cmd", cmd.Command)
		return types.Result{Changed: true, Message: "Would pull image: " + image}
	}

	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return types.Result{
			Changed: false,
			Message: "Failed to pull image: " + image,
			Error:   fmt.Errorf("docker pull %s failed: %w\nOutput: %s", image, err, output),
		}
	}

	details := map[string]string{"image": image, "output": output}
	if digest := imageRepoDigest(cfg, image); digest != "" {
		details["repo-digest"] = digest
	}
	return types.Result{Changed: true, Message: "Image pulled: " + image, Details: details}
}

// SetArgs sets the pull arguments.
func (d *DockerPull) SetArgs(args map[string]string) types.RunnableInterface {
	d.BaseSkill.SetArgs(args)
	return d
}

// SetArg sets a single pull argument.
func (d *DockerPull) SetArg(key, value string) types.RunnableInterface {
	d.BaseSkill.SetArg(key, value)
	return d
}

// SetImage sets the image reference.
func (d *DockerPull) SetImage(image string) *DockerPull {
	d.BaseSkill.SetArg(ArgImage, image)
	return d
}

// SetAlwaysPull controls whether the image is pulled even when present locally.
func (d *DockerPull) SetAlwaysPull(always bool) *DockerPull {
	d.BaseSkill.SetArg(ArgAlwaysPull, fmt.Sprintf("%t", always))
	return d
}

// SetPlatform sets the target platform.
func (d *DockerPull) SetPlatform(platform string) *DockerPull {
	d.BaseSkill.SetArg(ArgPlatform, platform)
	return d
}

// SetID sets the skill ID.
func (d *DockerPull) SetID(id string) types.RunnableInterface {
	d.BaseSkill.SetID(id)
	return d
}

// SetDescription sets the skill description.
func (d *DockerPull) SetDescription(description string) types.RunnableInterface {
	d.BaseSkill.SetDescription(description)
	return d
}

// SetTimeout sets the skill timeout.
func (d *DockerPull) SetTimeout(timeout time.Duration) types.RunnableInterface {
	d.BaseSkill.SetTimeout(timeout)
	return d
}

// WithNodeConfig sets the node config and returns DockerPull for chaining.
func (d *DockerPull) WithNodeConfig(cfg types.NodeConfig) *DockerPull {
	d.BaseSkill.SetNodeConfig(cfg)
	return d
}

// NewDockerPull creates a new docker-pull skill.
func NewDockerPull() *DockerPull {
	pb := types.NewBaseSkill()
	pb.SetID(skills.IDDockerPull)
	pb.SetDescription("Pull a Docker image from a registry")
	return &DockerPull{BaseSkill: pb}
}

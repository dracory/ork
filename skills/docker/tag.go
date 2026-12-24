package docker

import (
	"fmt"
	"time"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// DockerTag creates a target tag for an existing local source image.
type DockerTag struct {
	*types.BaseSkill
}

// Compile-time assertion that DockerTag implements types.RunnableInterface.
var _ types.RunnableInterface = (*DockerTag)(nil)

// Check determines whether the target tag needs to be created.
func (d *DockerTag) Check() (bool, error) {
	source := d.GetArg(ArgSource)
	target := d.GetArg(ArgTarget)
	if source == "" {
		return false, fmt.Errorf("no source image specified: set the %q argument", ArgSource)
	}
	if target == "" {
		return false, fmt.Errorf("no target image specified: set the %q argument", ArgTarget)
	}

	cfg := d.GetNodeConfig()
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would check if image tag exists", "source", source, "target", target)
		return true, nil
	}
	if err := requireDocker(cfg); err != nil {
		return false, err
	}
	sourceID, err := imageID(cfg, source)
	if err != nil {
		return false, fmt.Errorf("source image %s does not exist locally", source)
	}
	targetID, err := imageID(cfg, target)
	if err != nil {
		return true, nil
	}
	return normalizeImageID(sourceID) != normalizeImageID(targetID), nil
}

// Run creates the image tag.
func (d *DockerTag) Run() types.Result {
	source := d.GetArg(ArgSource)
	target := d.GetArg(ArgTarget)
	if source == "" || target == "" {
		return types.Result{Changed: false, Message: "Source and target images are required", Error: fmt.Errorf("set the %q and %q arguments", ArgSource, ArgTarget)}
	}

	cfg := d.GetNodeConfig()
	needsChange, err := d.Check()
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to check image tag state", Error: err}
	}
	if !needsChange {
		return types.Result{Changed: false, Message: "Image tag already exists: " + target}
	}

	cmd := dockerCommand(
		fmt.Sprintf("docker tag %s %s", skills.ShellEscapeArg(source), skills.ShellEscapeArg(target)),
		"Tag image: "+source+" as "+target,
	)
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would tag image", "cmd", cmd.Command)
		return types.Result{Changed: true, Message: "Would tag image: " + source + " as " + target}
	}

	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to tag image", Error: fmt.Errorf("docker tag failed: %w\nOutput: %s", err, output)}
	}
	return types.Result{
		Changed: true,
		Message: "Image tagged: " + source + " as " + target,
		Details: map[string]string{"source": source, "target": target, "output": output},
	}
}

// SetArgs sets the tag arguments.
func (d *DockerTag) SetArgs(args map[string]string) types.RunnableInterface {
	d.BaseSkill.SetArgs(args)
	return d
}

// SetArg sets a single tag argument.
func (d *DockerTag) SetArg(key, value string) types.RunnableInterface {
	d.BaseSkill.SetArg(key, value)
	return d
}

// SetSource sets the source image.
func (d *DockerTag) SetSource(source string) *DockerTag {
	d.BaseSkill.SetArg(ArgSource, source)
	return d
}

// SetTarget sets the target image tag.
func (d *DockerTag) SetTarget(target string) *DockerTag {
	d.BaseSkill.SetArg(ArgTarget, target)
	return d
}

// SetID sets the skill ID.
func (d *DockerTag) SetID(id string) types.RunnableInterface {
	d.BaseSkill.SetID(id)
	return d
}

// SetDescription sets the skill description.
func (d *DockerTag) SetDescription(description string) types.RunnableInterface {
	d.BaseSkill.SetDescription(description)
	return d
}

// SetTimeout sets the skill timeout.
func (d *DockerTag) SetTimeout(timeout time.Duration) types.RunnableInterface {
	d.BaseSkill.SetTimeout(timeout)
	return d
}

// WithNodeConfig sets the node config and returns DockerTag for chaining.
func (d *DockerTag) WithNodeConfig(cfg types.NodeConfig) *DockerTag {
	d.BaseSkill.SetNodeConfig(cfg)
	return d
}

// NewDockerTag creates a new docker-tag skill.
func NewDockerTag() *DockerTag {
	pb := types.NewBaseSkill()
	pb.SetID(skills.IDDockerTag)
	pb.SetDescription("Tag a local Docker image")
	return &DockerTag{BaseSkill: pb}
}

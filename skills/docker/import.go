package docker

import (
	"fmt"
	"strings"
	"time"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// DockerImport imports a flat rootfs tarball as a Docker image. The tarball
// path is remote; transferring files to the server is outside this skill's scope.
type DockerImport struct {
	*types.BaseSkill
}

// Compile-time assertion that DockerImport implements types.RunnableInterface.
var _ types.RunnableInterface = (*DockerImport)(nil)

// Check determines whether the target image needs to be imported.
func (d *DockerImport) Check() (bool, error) {
	tarball := d.GetArg(ArgTarball)
	image := d.GetArg(ArgImage)
	if tarball == "" {
		return false, fmt.Errorf("no tarball specified: set the %q argument", ArgTarball)
	}
	if image == "" {
		return false, fmt.Errorf("no image specified: set the %q argument", ArgImage)
	}

	cfg := d.GetNodeConfig()
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would check if imported image exists", "tarball", tarball, "image", image)
		return true, nil
	}
	if err := requireDocker(cfg); err != nil {
		return false, err
	}
	if !remoteFileExists(cfg, tarball) {
		return false, fmt.Errorf("tarball %s does not exist on the remote host", tarball)
	}
	return !imageExists(cfg, image), nil
}

// Run imports the tarball as an image.
func (d *DockerImport) Run() types.Result {
	tarball := d.GetArg(ArgTarball)
	image := d.GetArg(ArgImage)
	if tarball == "" || image == "" {
		return types.Result{Changed: false, Message: "Tarball and image are required", Error: fmt.Errorf("set the %q and %q arguments", ArgTarball, ArgImage)}
	}

	cfg := d.GetNodeConfig()
	needsChange, err := d.Check()
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to check imported image state", Error: err}
	}
	if !needsChange {
		return types.Result{Changed: false, Message: "Image already exists: " + image}
	}

	parts := []string{"docker", "import"}
	if platform := d.GetArg(ArgPlatform); platform != "" {
		parts = append(parts, "--platform", skills.ShellEscapeArg(platform))
	}
	for _, change := range splitCommaValues(d.GetArg(ArgChanges)) {
		parts = append(parts, "--change", skills.ShellEscapeArg(change))
	}
	parts = append(parts, skills.ShellEscapeArg(tarball), skills.ShellEscapeArg(image))
	cmd := dockerCommand(strings.Join(parts, " "), "Import image: "+image)

	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would import image", "cmd", cmd.Command)
		return types.Result{Changed: true, Message: "Would import image: " + image}
	}

	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to import image", Error: fmt.Errorf("docker import failed: %w\nOutput: %s", err, output)}
	}
	return types.Result{
		Changed: true,
		Message: "Image imported: " + image,
		Details: map[string]string{"image": image, "tarball": tarball, "output": strings.TrimSpace(output)},
	}
}

// SetArgs sets the import arguments.
func (d *DockerImport) SetArgs(args map[string]string) types.RunnableInterface {
	d.BaseSkill.SetArgs(args)
	return d
}

// SetArg sets a single import argument.
func (d *DockerImport) SetArg(key, value string) types.RunnableInterface {
	d.BaseSkill.SetArg(key, value)
	return d
}

// SetTarball sets the remote tarball path.
func (d *DockerImport) SetTarball(tarball string) *DockerImport {
	d.BaseSkill.SetArg(ArgTarball, tarball)
	return d
}

// SetImage sets the target image reference.
func (d *DockerImport) SetImage(image string) *DockerImport {
	d.BaseSkill.SetArg(ArgImage, image)
	return d
}

// SetChanges sets comma-separated Dockerfile instructions for --change.
func (d *DockerImport) SetChanges(changes string) *DockerImport {
	d.BaseSkill.SetArg(ArgChanges, changes)
	return d
}

// SetPlatform sets the target platform.
func (d *DockerImport) SetPlatform(platform string) *DockerImport {
	d.BaseSkill.SetArg(ArgPlatform, platform)
	return d
}

// SetID sets the skill ID.
func (d *DockerImport) SetID(id string) types.RunnableInterface {
	d.BaseSkill.SetID(id)
	return d
}

// SetDescription sets the skill description.
func (d *DockerImport) SetDescription(description string) types.RunnableInterface {
	d.BaseSkill.SetDescription(description)
	return d
}

// SetTimeout sets the skill timeout.
func (d *DockerImport) SetTimeout(timeout time.Duration) types.RunnableInterface {
	d.BaseSkill.SetTimeout(timeout)
	return d
}

// WithNodeConfig sets the node config and returns DockerImport for chaining.
func (d *DockerImport) WithNodeConfig(cfg types.NodeConfig) *DockerImport {
	d.BaseSkill.SetNodeConfig(cfg)
	return d
}

// NewDockerImport creates a new docker-import skill.
func NewDockerImport() *DockerImport {
	pb := types.NewBaseSkill()
	pb.SetID(skills.IDDockerImport)
	pb.SetDescription("Import a flat tarball as a Docker image")
	return &DockerImport{BaseSkill: pb}
}

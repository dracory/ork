package docker

import (
	"fmt"
	"strings"
	"time"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// DockerLoad loads images and metadata from a Docker save archive. The
// tarball path is remote; transferring files to the server is outside this
// skill's scope.
type DockerLoad struct {
	*types.BaseSkill
}

// Compile-time assertion that DockerLoad implements types.RunnableInterface.
var _ types.RunnableInterface = (*DockerLoad)(nil)

// Check determines whether any tagged image in the archive is missing.
func (d *DockerLoad) Check() (bool, error) {
	tarball := d.GetArg(ArgTarball)
	if tarball == "" {
		return false, fmt.Errorf("no tarball specified: set the %q argument", ArgTarball)
	}

	cfg := d.GetNodeConfig()
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would check images in Docker archive", "tarball", tarball)
		return true, nil
	}
	if err := requireDocker(cfg); err != nil {
		return false, err
	}
	if !remoteFileExists(cfg, tarball) {
		return false, fmt.Errorf("tarball %s does not exist on the remote host", tarball)
	}

	platform := d.GetArg(ArgPlatform)
	useOCI := dockerStore(cfg) != dockerImageStoreClassic || platform != ""
	entries, err := loadArchiveEntries(cfg, tarball, useOCI)
	if err != nil || len(entries) == 0 {
		// Identity cannot be established safely. Let docker load run so it can
		// either import the archive or surface Docker's own archive error.
		return true, nil
	}

	matchedEntries := false
	for _, entry := range entries {
		if !archiveEntryMatchesPlatform(entry, platform) {
			continue
		}
		matchedEntries = true
		if !archiveImagePresent(cfg, entry, platform) {
			return true, nil
		}
	}
	if !matchedEntries {
		// Docker load --platform will provide the definitive platform error.
		return true, nil
	}
	return false, nil
}

// Run loads the archive into Docker.
func (d *DockerLoad) Run() types.Result {
	tarball := d.GetArg(ArgTarball)
	if tarball == "" {
		return types.Result{Changed: false, Message: "No tarball specified", Error: fmt.Errorf("no tarball specified: set the %q argument", ArgTarball)}
	}

	cfg := d.GetNodeConfig()
	needsChange, err := d.Check()
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to check Docker archive state", Error: err}
	}
	if !needsChange {
		return types.Result{Changed: false, Message: "All images in archive already exist"}
	}

	parts := []string{"docker", "load", "-i", skills.ShellEscapeArg(tarball)}
	if platform := d.GetArg(ArgPlatform); platform != "" {
		parts = append(parts, "--platform", skills.ShellEscapeArg(platform))
	}
	if isTrue(d.GetArg(ArgQuiet)) {
		parts = append(parts, "--quiet")
	}
	cmd := dockerCommand(strings.Join(parts, " "), "Load Docker image archive: "+tarball)

	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would load image archive", "cmd", cmd.Command)
		return types.Result{Changed: true, Message: "Would load image archive: " + tarball}
	}

	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to load image archive", Error: fmt.Errorf("docker load failed: %w\nOutput: %s", err, output)}
	}
	return types.Result{
		Changed: true,
		Message: "Image archive loaded: " + tarball,
		Details: map[string]string{"tarball": tarball, "output": strings.TrimSpace(output)},
	}
}

// SetArgs sets the load arguments.
func (d *DockerLoad) SetArgs(args map[string]string) types.RunnableInterface {
	d.BaseSkill.SetArgs(args)
	return d
}

// SetArg sets a single load argument.
func (d *DockerLoad) SetArg(key, value string) types.RunnableInterface {
	d.BaseSkill.SetArg(key, value)
	return d
}

// SetTarball sets the remote archive path.
func (d *DockerLoad) SetTarball(tarball string) *DockerLoad {
	d.BaseSkill.SetArg(ArgTarball, tarball)
	return d
}

// SetPlatform sets the platform to load.
func (d *DockerLoad) SetPlatform(platform string) *DockerLoad {
	d.BaseSkill.SetArg(ArgPlatform, platform)
	return d
}

// SetQuiet controls quiet output.
func (d *DockerLoad) SetQuiet(quiet bool) *DockerLoad {
	d.BaseSkill.SetArg(ArgQuiet, fmt.Sprintf("%t", quiet))
	return d
}

// SetID sets the skill ID.
func (d *DockerLoad) SetID(id string) types.RunnableInterface {
	d.BaseSkill.SetID(id)
	return d
}

// SetDescription sets the skill description.
func (d *DockerLoad) SetDescription(description string) types.RunnableInterface {
	d.BaseSkill.SetDescription(description)
	return d
}

// SetTimeout sets the skill timeout.
func (d *DockerLoad) SetTimeout(timeout time.Duration) types.RunnableInterface {
	d.BaseSkill.SetTimeout(timeout)
	return d
}

// WithNodeConfig sets the node config and returns DockerLoad for chaining.
func (d *DockerLoad) WithNodeConfig(cfg types.NodeConfig) *DockerLoad {
	d.BaseSkill.SetNodeConfig(cfg)
	return d
}

// NewDockerLoad creates a new docker-load skill.
func NewDockerLoad() *DockerLoad {
	pb := types.NewBaseSkill()
	pb.SetID(skills.IDDockerLoad)
	pb.SetDescription("Load a Docker save archive")
	return &DockerLoad{BaseSkill: pb}
}

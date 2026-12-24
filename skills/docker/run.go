package docker

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// DockerRun runs a Docker container idempotently. If the container is absent
// it is created; if it exists but is stopped it is started; if it is already
// running no change is made. Set force=true to stop, remove, and recreate it.
type DockerRun struct {
	*types.BaseSkill
}

// Compile-time assertion that DockerRun implements types.RunnableInterface.
var _ types.RunnableInterface = (*DockerRun)(nil)

// Check determines whether the container needs to be created or started.
func (d *DockerRun) Check() (bool, error) {
	cfg := d.GetNodeConfig()
	if err := d.validate(); err != nil {
		return false, err
	}
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would check if container is running", "name", d.GetArg(ArgName))
		return true, nil
	}
	if err := requireDocker(cfg); err != nil {
		return false, err
	}
	if isTrue(d.GetArg(ArgForce)) {
		return true, nil
	}
	return !containerRunning(cfg, d.GetArg(ArgName)), nil
}

// Run creates or starts the container.
func (d *DockerRun) Run() types.Result {
	if err := d.validate(); err != nil {
		return types.Result{Changed: false, Message: "Invalid docker-run arguments", Error: err}
	}

	cfg := d.GetNodeConfig()
	name := d.GetArg(ArgName)
	image := d.GetArg(ArgImage)

	if cfg.IsDryRunMode {
		cmdStr, err := d.buildRunCommand()
		if err != nil {
			return types.Result{Changed: false, Message: "Invalid docker-run command", Error: err}
		}
		cfg.GetLoggerOrDefault().Info("dry-run: would create or start container", "cmd", cmdStr, "name", name)
		return types.Result{Changed: true, Message: "Would create or start container: " + name}
	}

	needsChange, err := d.Check()
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to check container state", Error: err}
	}
	if !needsChange {
		if isTrue(d.GetArg(ArgWait)) {
			if err := d.waitForContainer(cfg); err != nil {
				return types.Result{Changed: false, Message: "Container is running but not healthy: " + name, Error: err}
			}
		}
		return types.Result{Changed: false, Message: "Container already running: " + name}
	}

	// Prepare the replacement image before any destructive recreation step so
	// a missing image or failed pull leaves the existing container untouched.
	if result := d.ensureImage(cfg); result.Error != nil {
		return result
	}

	if isTrue(d.GetArg(ArgForce)) && containerExists(cfg, name) {
		if containerRunning(cfg, name) {
			if result := stopContainer(cfg, name, d.GetArg(ArgTimeout), d.GetArg(ArgSignal)); result.Error != nil {
				return result
			}
		}
		cmd := dockerCommand(fmt.Sprintf("docker rm -f %s", skills.ShellEscapeArg(name)), "Remove container for recreation: "+name)
		if output, err := ssh.Run(cfg, cmd); err != nil {
			return types.Result{Changed: false, Message: "Failed to remove container for recreation", Error: fmt.Errorf("docker rm failed: %w\nOutput: %s", err, output)}
		}
	}

	startedExisting := false
	if !isTrue(d.GetArg(ArgForce)) && containerExists(cfg, name) && !containerRunning(cfg, name) {
		cmd := dockerCommand(fmt.Sprintf("docker start %s", skills.ShellEscapeArg(name)), "Start existing container: "+name)
		output, err := ssh.Run(cfg, cmd)
		if err != nil {
			return types.Result{Changed: false, Message: "Failed to start container", Error: fmt.Errorf("docker start %s failed: %w\nOutput: %s", name, err, output)}
		}
		startedExisting = true
	} else {
		cmdStr, err := d.buildRunCommand()
		if err != nil {
			return types.Result{Changed: false, Message: "Invalid docker-run command", Error: err}
		}
		cmd := dockerCommand(cmdStr, "Run container: "+name+" from "+image)
		output, err := ssh.Run(cfg, cmd)
		if err != nil {
			return types.Result{
				Changed: false,
				Message: "Failed to run container",
				Error:   fmt.Errorf("failed to run container %s: %w\nOutput: %s", name, err, output),
			}
		}
	}

	if isTrue(d.GetArg(ArgWait)) {
		if err := d.waitForContainer(cfg); err != nil {
			return types.Result{Changed: true, Message: "Container started but did not reach a healthy state", Error: err}
		}
	}

	message := "Container running: " + name
	if startedExisting {
		message = "Container started: " + name
	}
	details := map[string]string{"name": name, "image": image}
	if digest := imageRepoDigest(cfg, image); digest != "" {
		details["repo-digest"] = digest
	}
	return types.Result{Changed: true, Message: message, Details: details}
}

// validate validates required arguments and enum values.
func (d *DockerRun) validate() error {
	if d.GetArg(ArgName) == "" {
		return fmt.Errorf("no container name specified: set the %q argument", ArgName)
	}
	if d.GetArg(ArgImage) == "" {
		return fmt.Errorf("no image specified: set the %q argument", ArgImage)
	}
	pull := d.GetArg(ArgPull)
	if pull == "" {
		pull = DefaultPull
	}
	if pull != PullMissing && pull != PullAlways && pull != PullNever {
		return fmt.Errorf("invalid %q value %q: expected missing, always, or never", ArgPull, pull)
	}
	if d.GetArg(ArgCommand) != "" || d.GetArg(ArgArgs) != "" {
		if _, err := escapedCommandLine(d.GetArg(ArgCommand), d.GetArg(ArgArgs)); err != nil {
			return err
		}
	}
	return nil
}

// ensureImage applies the configured pull policy.
func (d *DockerRun) ensureImage(cfg types.NodeConfig) types.Result {
	image := d.GetArg(ArgImage)
	pull := d.GetArg(ArgPull)
	if pull == "" {
		pull = DefaultPull
	}

	shouldPull := pull == PullAlways || (pull == PullMissing && !imageExists(cfg, image))
	if pull == PullNever && !imageExists(cfg, image) {
		return types.Result{Changed: false, Message: "Image not present and pull policy is never", Error: fmt.Errorf("image %s not present and pull=never", image)}
	}
	if !shouldPull {
		return types.Result{}
	}

	cmd := dockerCommand(fmt.Sprintf("docker pull %s", skills.ShellEscapeArg(image)), "Pull image: "+image)
	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to pull image", Error: fmt.Errorf("docker pull %s failed: %w\nOutput: %s", image, err, output)}
	}
	return types.Result{}
}

// buildRunCommand constructs the shell-safe docker run command.
func (d *DockerRun) buildRunCommand() (string, error) {
	name := d.GetArg(ArgName)
	image := d.GetArg(ArgImage)
	parts := []string{"docker", "run", "--name", skills.ShellEscapeArg(name)}

	detach := d.GetArg(ArgDetach)
	if detach == "" {
		detach = DefaultDetach
	}
	if isTrue(detach) {
		parts = append(parts, "-d")
	}

	restart := d.GetArg(ArgRestart)
	if restart == "" {
		restart = DefaultRestart
	}
	if restart != "" {
		parts = append(parts, "--restart", skills.ShellEscapeArg(restart))
	}
	for _, port := range splitCommaValues(d.GetArg(ArgPorts)) {
		parts = append(parts, "-p", skills.ShellEscapeArg(port))
	}
	for _, env := range splitCommaValues(d.GetArg(ArgEnv)) {
		parts = append(parts, "-e", skills.ShellEscapeArg(env))
	}
	for _, volume := range splitCommaValues(d.GetArg(ArgVolumes)) {
		parts = append(parts, "-v", skills.ShellEscapeArg(volume))
	}
	if network := d.GetArg(ArgNetwork); network != "" {
		parts = append(parts, "--network", skills.ShellEscapeArg(network))
	}
	if user := d.GetArg(ArgUser); user != "" {
		parts = append(parts, "--user", skills.ShellEscapeArg(user))
	}
	if workdir := d.GetArg(ArgWorkdir); workdir != "" {
		parts = append(parts, "--workdir", skills.ShellEscapeArg(workdir))
	}

	parts = append(parts, skills.ShellEscapeArg(image))
	if d.GetArg(ArgCommand) != "" || d.GetArg(ArgArgs) != "" {
		commandLine, err := escapedCommandLine(d.GetArg(ArgCommand), d.GetArg(ArgArgs))
		if err != nil {
			return "", err
		}
		parts = append(parts, commandLine)
	}
	return strings.Join(parts, " "), nil
}

// waitForContainer waits for the container to report healthy, or running when
// no health check is configured.
func (d *DockerRun) waitForContainer(cfg types.NodeConfig) error {
	name := d.GetArg(ArgName)
	timeoutSeconds, err := strconv.Atoi(d.GetArg(ArgWaitTimeout))
	if d.GetArg(ArgWaitTimeout) == "" {
		timeoutSeconds, err = strconv.Atoi(DefaultWaitTimeout)
	}
	if err != nil || timeoutSeconds <= 0 {
		return fmt.Errorf("invalid %q value %q: expected a positive integer", ArgWaitTimeout, d.GetArg(ArgWaitTimeout))
	}

	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	cmd := dockerCommand(
		fmt.Sprintf("docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' %s", skills.ShellEscapeArg(name)),
		"Inspect container health: "+name,
	)
	for {
		output, err := ssh.Run(cfg, cmd)
		status := strings.TrimSpace(output)
		if err == nil && (status == "healthy" || status == "running") {
			return nil
		}
		if time.Now().After(deadline) {
			if err != nil {
				return fmt.Errorf("timed out waiting for container %s health: %w", name, err)
			}
			return fmt.Errorf("timed out waiting for container %s to become healthy or running (last state: %s)", name, status)
		}
		time.Sleep(time.Second)
	}
}

// SetArgs sets the run arguments.
func (d *DockerRun) SetArgs(args map[string]string) types.RunnableInterface {
	d.BaseSkill.SetArgs(args)
	return d
}

// SetArg sets a single run argument.
func (d *DockerRun) SetArg(key, value string) types.RunnableInterface {
	d.BaseSkill.SetArg(key, value)
	return d
}

// SetName sets the container name.
func (d *DockerRun) SetName(name string) *DockerRun {
	d.BaseSkill.SetArg(ArgName, name)
	return d
}

// SetImage sets the image reference.
func (d *DockerRun) SetImage(image string) *DockerRun {
	d.BaseSkill.SetArg(ArgImage, image)
	return d
}

// SetPorts sets comma-separated port mappings.
func (d *DockerRun) SetPorts(ports string) *DockerRun {
	d.BaseSkill.SetArg(ArgPorts, ports)
	return d
}

// SetEnv sets comma-separated environment variables.
func (d *DockerRun) SetEnv(env string) *DockerRun {
	d.BaseSkill.SetArg(ArgEnv, env)
	return d
}

// SetVolumes sets comma-separated volume mounts.
func (d *DockerRun) SetVolumes(volumes string) *DockerRun {
	d.BaseSkill.SetArg(ArgVolumes, volumes)
	return d
}

// SetNetwork sets the container network.
func (d *DockerRun) SetNetwork(network string) *DockerRun {
	d.BaseSkill.SetArg(ArgNetwork, network)
	return d
}

// SetRestart sets the restart policy.
func (d *DockerRun) SetRestart(restart string) *DockerRun {
	d.BaseSkill.SetArg(ArgRestart, restart)
	return d
}

// SetUser sets the container user.
func (d *DockerRun) SetUser(user string) *DockerRun {
	d.BaseSkill.SetArg(ArgUser, user)
	return d
}

// SetWorkdir sets the container working directory.
func (d *DockerRun) SetWorkdir(workdir string) *DockerRun {
	d.BaseSkill.SetArg(ArgWorkdir, workdir)
	return d
}

// SetCommand sets the command executed by the container.
func (d *DockerRun) SetCommand(command string) *DockerRun {
	d.BaseSkill.SetArg(ArgCommand, command)
	return d
}

// SetCommandArgs sets command arguments.
func (d *DockerRun) SetCommandArgs(args string) *DockerRun {
	d.BaseSkill.SetArg(ArgArgs, args)
	return d
}

// SetForce controls container recreation.
func (d *DockerRun) SetForce(force bool) *DockerRun {
	d.BaseSkill.SetArg(ArgForce, fmt.Sprintf("%t", force))
	return d
}

// SetDetach controls detached execution.
func (d *DockerRun) SetDetach(detach bool) *DockerRun {
	d.BaseSkill.SetArg(ArgDetach, fmt.Sprintf("%t", detach))
	return d
}

// SetPull sets the pull policy: missing, always, or never.
func (d *DockerRun) SetPull(pull string) *DockerRun {
	d.BaseSkill.SetArg(ArgPull, pull)
	return d
}

// SetWait controls whether to wait for a healthy or running state.
func (d *DockerRun) SetWait(wait bool) *DockerRun {
	d.BaseSkill.SetArg(ArgWait, fmt.Sprintf("%t", wait))
	return d
}

// SetWaitTimeout sets the wait timeout in seconds.
func (d *DockerRun) SetWaitTimeout(timeout int) *DockerRun {
	d.BaseSkill.SetArg(ArgWaitTimeout, strconv.Itoa(timeout))
	return d
}

// SetID sets the skill ID.
func (d *DockerRun) SetID(id string) types.RunnableInterface {
	d.BaseSkill.SetID(id)
	return d
}

// SetDescription sets the skill description.
func (d *DockerRun) SetDescription(description string) types.RunnableInterface {
	d.BaseSkill.SetDescription(description)
	return d
}

// SetTimeout sets the skill timeout.
func (d *DockerRun) SetTimeout(timeout time.Duration) types.RunnableInterface {
	d.BaseSkill.SetTimeout(timeout)
	return d
}

// WithNodeConfig sets the node config and returns DockerRun for chaining.
func (d *DockerRun) WithNodeConfig(cfg types.NodeConfig) *DockerRun {
	d.BaseSkill.SetNodeConfig(cfg)
	return d
}

// NewDockerRun creates a new docker-run skill.
func NewDockerRun() *DockerRun {
	pb := types.NewBaseSkill()
	pb.SetID(skills.IDDockerRun)
	pb.SetDescription("Run a Docker container (idempotent: creates if absent, starts if stopped)")
	return &DockerRun{BaseSkill: pb}
}

package docker

import (
	"fmt"
	"strings"
	"time"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// DockerExec executes a command inside a running container. Exec is
// intentionally non-idempotent: every successful Run reports a change.
type DockerExec struct {
	*types.BaseSkill
}

// Compile-time assertion that DockerExec implements types.RunnableInterface.
var _ types.RunnableInterface = (*DockerExec)(nil)

// Check always returns true because exec is an explicit one-shot action.
func (d *DockerExec) Check() (bool, error) {
	if d.GetArg(ArgName) == "" {
		return false, fmt.Errorf("no container name specified: set the %q argument", ArgName)
	}
	if d.GetArg(ArgCommand) == "" {
		return false, fmt.Errorf("no command specified: set the %q argument", ArgCommand)
	}
	if _, err := escapedCommandLine(d.GetArg(ArgCommand), d.GetArg(ArgArgs)); err != nil {
		return false, err
	}
	return true, nil
}

// Run executes the command in the container.
func (d *DockerExec) Run() types.Result {
	name := d.GetArg(ArgName)
	if name == "" || d.GetArg(ArgCommand) == "" {
		return types.Result{Changed: false, Message: "Container name and command are required", Error: fmt.Errorf("set the %q and %q arguments", ArgName, ArgCommand)}
	}
	commandLine, err := escapedCommandLine(d.GetArg(ArgCommand), d.GetArg(ArgArgs))
	if err != nil {
		return types.Result{Changed: false, Message: "Invalid exec command", Error: err}
	}

	cfg := d.GetNodeConfig()
	if cfg.IsDryRunMode {
		cfg.GetLoggerOrDefault().Info("dry-run: would execute command in container", "name", name)
		return types.Result{Changed: true, Message: "Would execute command in container: " + name}
	}
	if err := requireDocker(cfg); err != nil {
		return types.Result{Changed: false, Message: "Docker is unavailable", Error: err}
	}
	if !containerRunning(cfg, name) {
		return types.Result{Changed: false, Message: "Container is not running: " + name, Error: fmt.Errorf("container %s is not running", name)}
	}

	parts := []string{"docker", "exec"}
	if isTrue(d.GetArg(ArgDetach)) {
		parts = append(parts, "--detach")
	}
	if d.GetArg(ArgStdin) != "" {
		parts = append(parts, "--interactive")
	}
	for _, env := range splitCommaValues(d.GetArg(ArgEnv)) {
		parts = append(parts, "-e", skills.ShellEscapeArg(env))
	}
	if user := d.GetArg(ArgUser); user != "" {
		parts = append(parts, "--user", skills.ShellEscapeArg(user))
	}
	if workdir := d.GetArg(ArgWorkdir); workdir != "" {
		parts = append(parts, "--workdir", skills.ShellEscapeArg(workdir))
	}
	parts = append(parts, skills.ShellEscapeArg(name), commandLine)

	cmd := dockerCommand(strings.Join(parts, " "), "Execute command in container: "+name)
	cmd.Stdin = d.GetArg(ArgStdin)
	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return types.Result{Changed: false, Message: "Failed to execute command in container: " + name, Error: fmt.Errorf("docker exec %s failed: %w\nOutput: %s", name, err, output)}
	}
	return types.Result{
		Changed: true,
		Message: strings.TrimSpace(output),
		Details: map[string]string{"name": name, "output": output},
	}
}

// SetArgs sets the exec arguments.
func (d *DockerExec) SetArgs(args map[string]string) types.RunnableInterface {
	d.BaseSkill.SetArgs(args)
	return d
}

// SetArg sets a single exec argument.
func (d *DockerExec) SetArg(key, value string) types.RunnableInterface {
	d.BaseSkill.SetArg(key, value)
	return d
}

// SetName sets the container name.
func (d *DockerExec) SetName(name string) *DockerExec {
	d.BaseSkill.SetArg(ArgName, name)
	return d
}

// SetCommand sets the command to execute.
func (d *DockerExec) SetCommand(command string) *DockerExec {
	d.BaseSkill.SetArg(ArgCommand, command)
	return d
}

// SetCommandArgs sets command arguments.
func (d *DockerExec) SetCommandArgs(args string) *DockerExec {
	d.BaseSkill.SetArg(ArgArgs, args)
	return d
}

// SetStdin sets input piped to the command.
func (d *DockerExec) SetStdin(stdin string) *DockerExec {
	d.BaseSkill.SetArg(ArgStdin, stdin)
	return d
}

// SetEnv sets comma-separated environment variables.
func (d *DockerExec) SetEnv(env string) *DockerExec {
	d.BaseSkill.SetArg(ArgEnv, env)
	return d
}

// SetUser sets the exec user.
func (d *DockerExec) SetUser(user string) *DockerExec {
	d.BaseSkill.SetArg(ArgUser, user)
	return d
}

// SetWorkdir sets the exec working directory.
func (d *DockerExec) SetWorkdir(workdir string) *DockerExec {
	d.BaseSkill.SetArg(ArgWorkdir, workdir)
	return d
}

// SetDetach controls detached execution.
func (d *DockerExec) SetDetach(detach bool) *DockerExec {
	d.BaseSkill.SetArg(ArgDetach, fmt.Sprintf("%t", detach))
	return d
}

// SetID sets the skill ID.
func (d *DockerExec) SetID(id string) types.RunnableInterface {
	d.BaseSkill.SetID(id)
	return d
}

// SetDescription sets the skill description.
func (d *DockerExec) SetDescription(description string) types.RunnableInterface {
	d.BaseSkill.SetDescription(description)
	return d
}

// SetTimeout sets the skill timeout.
func (d *DockerExec) SetTimeout(timeout time.Duration) types.RunnableInterface {
	d.BaseSkill.SetTimeout(timeout)
	return d
}

// WithNodeConfig sets the node config and returns DockerExec for chaining.
func (d *DockerExec) WithNodeConfig(cfg types.NodeConfig) *DockerExec {
	d.BaseSkill.SetNodeConfig(cfg)
	return d
}

// NewDockerExec creates a new docker-exec skill.
func NewDockerExec() *DockerExec {
	pb := types.NewBaseSkill()
	pb.SetID(skills.IDDockerExec)
	pb.SetDescription("Execute a command in a running Docker container (non-idempotent)")
	return &DockerExec{BaseSkill: pb}
}

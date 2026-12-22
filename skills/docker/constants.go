// Package docker provides idempotent Docker Engine management skills.
package docker

// Argument key constants for use with GetArg/SetArg.
const (
	// ArgName specifies the container name.
	ArgName = "name"

	// ArgImage specifies the image reference, usually in name:tag form.
	ArgImage = "image"

	// ArgCommand specifies the command to execute.
	ArgCommand = "command"

	// ArgArgs specifies additional command arguments.
	ArgArgs = "args"

	// ArgStdin specifies input piped to docker exec.
	ArgStdin = "stdin"

	// ArgTarball specifies the remote path to a tarball.
	ArgTarball = "tarball"

	// ArgSource specifies the source image for tagging.
	ArgSource = "source"

	// ArgTarget specifies the target image reference for tagging.
	ArgTarget = "target"

	// ArgPorts specifies comma-separated port mappings, for example "8080:80,443:443".
	ArgPorts = "ports"

	// ArgEnv specifies comma-separated environment variables, for example "DEBUG=true,FOO=bar".
	ArgEnv = "env"

	// ArgVolumes specifies comma-separated volume mounts, for example "/host:/container".
	ArgVolumes = "volumes"

	// ArgNetwork specifies the container network.
	ArgNetwork = "network"

	// ArgRestart specifies the container restart policy.
	ArgRestart = "restart"

	// ArgUser specifies the user for container processes.
	ArgUser = "user"

	// ArgWorkdir specifies the working directory inside the container.
	ArgWorkdir = "workdir"

	// ArgForce forces recreation or removal where supported.
	ArgForce = "force"

	// ArgDetach controls detached execution.
	ArgDetach = "detach"

	// ArgChanges specifies comma-separated Dockerfile instructions for docker import --change.
	ArgChanges = "changes"

	// ArgTimeout specifies the stop or restart timeout in seconds.
	ArgTimeout = "timeout"

	// ArgSignal specifies the stop or restart signal.
	ArgSignal = "signal"

	// ArgAll controls whether all containers or images are shown.
	ArgAll = "all"

	// ArgFormat specifies the Docker output format.
	ArgFormat = "format"

	// ArgQuiet controls quiet output.
	ArgQuiet = "quiet"

	// ArgPlatform specifies the target platform for pull, import, or load operations.
	ArgPlatform = "platform"

	// ArgAddDockerGroup controls adding the SSH user to the docker group during installation.
	// The value may be a boolean or an explicit username.
	ArgAddDockerGroup = "add-docker-group"

	// ArgAlwaysPull forces docker-pull even when the image already exists locally.
	ArgAlwaysPull = "always-pull"

	// ArgPull controls docker-run image pulling: missing, always, or never.
	ArgPull = "pull"

	// ArgWait controls whether docker-run waits for a healthy or running state.
	ArgWait = "wait"

	// ArgWaitTimeout specifies the maximum wait time in seconds.
	ArgWaitTimeout = "wait-timeout"
)

// Defaults for Docker skills.
const (
	// DefaultDetach runs containers in the background.
	DefaultDetach = "true"

	// DefaultRestart uses Docker's unless-stopped restart policy.
	DefaultRestart = "unless-stopped"

	// DefaultTimeout matches Docker's default graceful stop timeout.
	DefaultTimeout = "10"

	// DefaultAll hides stopped containers and intermediate images by default.
	DefaultAll = "false"

	// DefaultForce does not force destructive operations by default.
	DefaultForce = "false"

	// DefaultPull pulls an image only when it is not present locally.
	DefaultPull = "missing"

	// DefaultWaitTimeout is the default maximum time to wait after container start.
	DefaultWaitTimeout = "60"
)

// Pull policy values supported by docker-run.
const (
	PullMissing = "missing"
	PullAlways  = "always"
	PullNever   = "never"
)

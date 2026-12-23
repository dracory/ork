package docker

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/dracory/ork/skills"
	"github.com/dracory/ork/ssh"
	"github.com/dracory/ork/types"
)

// dockerCommand creates a root-owned Docker command.
func dockerCommand(command, description string) types.Command {
	return types.Command{
		Command:     command,
		Description: description,
		BecomeUser:  "root",
		Required:    true,
	}
}

// rootShellCommand creates a root-owned compound shell command. The script is
// passed as one bash -c argument so pipes and redirections run with root
// privileges instead of being split by the outer SSH shell.
func rootShellCommand(script, description string) types.Command {
	return dockerCommand("bash -c "+skills.ShellEscapeArg(script), description)
}

// isTrue returns true if the string value represents a truthy value.
func isTrue(s string) bool {
	return s == "true" || s == "1" || s == "yes" || s == "on"
}

// splitCommaValues splits a comma-separated argument and discards empty items.
func splitCommaValues(value string) []string {
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			values = append(values, part)
		}
	}
	return values
}

// containerNames returns the exact names listed by docker ps.
func containerNames(cfg types.NodeConfig, all bool) (map[string]bool, error) {
	cmdStr := "docker ps --format '{{.Names}}'"
	if all {
		cmdStr = "docker ps -a --format '{{.Names}}'"
	}
	output, err := ssh.Run(cfg, dockerCommand(cmdStr, "List Docker container names"))
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		name := strings.TrimSpace(line)
		if name != "" {
			names[name] = true
		}
	}
	return names, nil
}

// containerExists checks if a container exists, whether running or stopped.
func containerExists(cfg types.NodeConfig, name string) bool {
	names, err := containerNames(cfg, true)
	return err == nil && names[name]
}

// containerRunning checks if a container is currently running.
func containerRunning(cfg types.NodeConfig, name string) bool {
	names, err := containerNames(cfg, false)
	return err == nil && names[name]
}

// imageExists checks if an image exists locally.
func imageExists(cfg types.NodeConfig, image string) bool {
	cmd := dockerCommand(
		fmt.Sprintf("docker image inspect %s >/dev/null 2>&1", skills.ShellEscapeArg(image)),
		"Check if image exists: "+image,
	)
	_, err := ssh.Run(cfg, cmd)
	return err == nil
}

// dockerInstalled checks if Docker Engine is installed and the daemon is running.
func dockerInstalled(cfg types.NodeConfig) bool {
	cmd := dockerCommand("docker info >/dev/null 2>&1", "Check if Docker is installed and daemon is running")
	_, err := ssh.Run(cfg, cmd)
	return err == nil
}

// remoteFileExists checks whether a file exists on the remote host.
func remoteFileExists(cfg types.NodeConfig, path string) bool {
	cmd := dockerCommand(
		fmt.Sprintf("test -f %s", skills.ShellEscapeArg(path)),
		"Check if remote file exists: "+path,
	)
	_, err := ssh.Run(cfg, cmd)
	return err == nil
}

// requireDocker returns an actionable error when Docker is unavailable.
func requireDocker(cfg types.NodeConfig) error {
	if dockerInstalled(cfg) {
		return nil
	}
	return fmt.Errorf("docker is not installed or the daemon is not running; run %q first", skills.IDDockerInstall)
}

// splitShellFields splits a command line into fields using POSIX-like quoting.
// It intentionally does not perform shell expansion; the fields are later
// escaped individually before being embedded in the outer SSH shell command.
func splitShellFields(input string) ([]string, error) {
	var fields []string
	var field strings.Builder
	var quote byte
	fieldStarted := false
	escaped := false

	flush := func() {
		fields = append(fields, field.String())
		field.Reset()
		fieldStarted = false
	}

	for i := 0; i < len(input); i++ {
		c := input[i]

		if escaped {
			field.WriteByte(c)
			fieldStarted = true
			escaped = false
			continue
		}

		if quote == '\'' {
			if c == '\'' {
				quote = 0
			} else {
				field.WriteByte(c)
			}
			fieldStarted = true
			continue
		}

		if quote == '"' {
			switch c {
			case '"':
				quote = 0
			case '\\':
				if i+1 < len(input) && strings.ContainsRune(`"\$`, rune(input[i+1])) {
					i++
					field.WriteByte(input[i])
				} else {
					field.WriteByte(c)
				}
			default:
				field.WriteByte(c)
			}
			fieldStarted = true
			continue
		}

		switch c {
		case '\\':
			escaped = true
			fieldStarted = true
		case '\'', '"':
			quote = c
			fieldStarted = true
		case ' ', '\t', '\n', '\r':
			if fieldStarted {
				flush()
			}
		default:
			field.WriteByte(c)
			fieldStarted = true
		}
	}

	if escaped {
		return nil, fmt.Errorf("command line ends with an unfinished escape")
	}
	if quote != 0 {
		return nil, fmt.Errorf("command line has an unterminated quote")
	}
	if fieldStarted {
		flush()
	}
	return fields, nil
}

// escapedCommandLine converts command and args into a shell-safe argv string.
func escapedCommandLine(command, args string) (string, error) {
	input := strings.TrimSpace(command)
	if strings.TrimSpace(args) != "" {
		if input != "" {
			input += " "
		}
		input += strings.TrimSpace(args)
	}
	fields, err := splitShellFields(input)
	if err != nil {
		return "", err
	}
	if len(fields) == 0 {
		return "", fmt.Errorf("no command specified")
	}
	escaped := make([]string, 0, len(fields))
	for _, field := range fields {
		escaped = append(escaped, skills.ShellEscapeArg(field))
	}
	return strings.Join(escaped, " "), nil
}

// imageRepoDigest returns the first repository digest for an image, when available.
func imageRepoDigest(cfg types.NodeConfig, image string) string {
	cmd := dockerCommand(
		fmt.Sprintf("docker image inspect --format '{{json .RepoDigests}}' %s", skills.ShellEscapeArg(image)),
		"Inspect image digests: "+image,
	)
	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return ""
	}
	var digests []string
	if err := json.Unmarshal([]byte(strings.TrimSpace(output)), &digests); err != nil || len(digests) == 0 {
		return ""
	}
	return digests[0]
}

// imageID returns the local image ID for an image reference.
func imageID(cfg types.NodeConfig, image string) (string, error) {
	cmd := dockerCommand(
		fmt.Sprintf("docker image inspect --format '{{.Id}}' %s", skills.ShellEscapeArg(image)),
		"Inspect image ID: "+image,
	)
	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(output)
	if id == "" {
		return "", fmt.Errorf("image %s has no local ID", image)
	}
	return id, nil
}

// imagePlatform returns the os/architecture[/variant] of a local image. An
// empty string means the platform could not be established.
func imagePlatform(cfg types.NodeConfig, image string) string {
	cmd := dockerCommand(
		fmt.Sprintf("docker image inspect %s", skills.ShellEscapeArg(image)),
		"Inspect image platform: "+image,
	)
	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return ""
	}
	var inspected []struct {
		OS           string `json:"Os"`
		Architecture string `json:"Architecture"`
		Variant      string `json:"Variant"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(output)), &inspected); err != nil || len(inspected) == 0 {
		return ""
	}
	platform := inspected[0].OS + "/" + inspected[0].Architecture
	if inspected[0].Variant != "" {
		platform += "/" + inspected[0].Variant
	}
	if inspected[0].OS == "" || inspected[0].Architecture == "" {
		return ""
	}
	return platform
}

// platformParts splits os/architecture[/variant] into lowercase components.
func platformParts(value string) (string, string, string) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(value)), "/")
	if len(parts) < 2 || len(parts) > 3 {
		return "", "", ""
	}
	variant := ""
	if len(parts) == 3 {
		variant = parts[2]
	}
	return parts[0], parts[1], variant
}

// platformMatches reports whether an actual image platform satisfies a
// requested platform. A request without a variant accepts any variant for the
// requested OS and architecture.
func platformMatches(actual, requested string) bool {
	actualOS, actualArch, actualVariant := platformParts(actual)
	requestedOS, requestedArch, requestedVariant := platformParts(requested)
	if actualOS == "" || requestedOS == "" {
		return false
	}
	if actualOS != requestedOS || actualArch != requestedArch {
		return false
	}
	return requestedVariant == "" || requestedVariant == actualVariant
}

// imageExistsForPlatform checks image existence and, when requested, verifies
// the local platform variant. If the platform cannot be established, the image
// is treated as absent so Docker can resolve the correct variant.
func imageExistsForPlatform(cfg types.NodeConfig, image, platform string) bool {
	if !imageExists(cfg, image) {
		return false
	}
	if platform == "" {
		return true
	}
	actual := imagePlatform(cfg, image)
	return actual != "" && platformMatches(actual, platform)
}

// archiveImageEntry describes one image entry in a docker save archive.
type archiveImageEntry struct {
	ID       string
	RepoTags []string
	Platform string
}

// archiveConfigID derives the image ID from a docker save config filename.
func archiveConfigID(configPath string) string {
	base := path.Base(configPath)
	id := strings.TrimSuffix(base, ".json")
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) != 64 {
		return ""
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return ""
		}
	}
	return "sha256:" + strings.ToLower(id)
}

// normalizeImageID adds the sha256 algorithm prefix when Docker omitted it.
func normalizeImageID(id string) string {
	id = strings.TrimSpace(id)
	if len(id) == 64 && !strings.Contains(id, ":") {
		return "sha256:" + strings.ToLower(id)
	}
	return id
}

// loadArchiveEntries extracts image identities from a docker save archive on
// the remote host. Platform metadata is best-effort; entries with unknown
// platforms are treated conservatively by the caller.
func loadArchiveEntries(cfg types.NodeConfig, tarball string) ([]archiveImageEntry, error) {
	cmd := dockerCommand(
		fmt.Sprintf("tar -xOf %s manifest.json", skills.ShellEscapeArg(tarball)),
		"Read image archive manifest: "+tarball,
	)
	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return nil, fmt.Errorf("failed to read image archive manifest: %w", err)
	}

	var manifest []struct {
		Config   string   `json:"Config"`
		RepoTags []string `json:"RepoTags"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(output)), &manifest); err != nil {
		return nil, fmt.Errorf("failed to parse image archive manifest: %w", err)
	}

	entries := make([]archiveImageEntry, 0, len(manifest))
	for _, item := range manifest {
		entry := archiveImageEntry{
			ID:       archiveConfigID(item.Config),
			RepoTags: item.RepoTags,
		}
		if item.Config != "" {
			configCmd := dockerCommand(
				fmt.Sprintf("tar -xOf %s %s", skills.ShellEscapeArg(tarball), skills.ShellEscapeArg(item.Config)),
				"Read image archive config: "+item.Config,
			)
			if configOutput, err := ssh.Run(cfg, configCmd); err == nil {
				var imageConfig struct {
					OS           string `json:"os"`
					Architecture string `json:"architecture"`
					Variant      string `json:"variant"`
				}
				if json.Unmarshal([]byte(strings.TrimSpace(configOutput)), &imageConfig) == nil && imageConfig.OS != "" && imageConfig.Architecture != "" {
					entry.Platform = imageConfig.OS + "/" + imageConfig.Architecture
					if imageConfig.Variant != "" {
						entry.Platform += "/" + imageConfig.Variant
					}
				}
			}
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// archiveEntryMatchesPlatform filters archive entries for docker load's
// optional platform selection. Unknown platforms are included so the load
// itself can resolve or fail with Docker's own error.
func archiveEntryMatchesPlatform(entry archiveImageEntry, requested string) bool {
	if requested == "" || entry.Platform == "" {
		return true
	}
	return platformMatches(entry.Platform, requested)
}

// archiveImagePresent reports whether the exact archive image and all of its
// tags already exist locally.
func archiveImagePresent(cfg types.NodeConfig, entry archiveImageEntry) bool {
	if entry.ID == "" {
		return false
	}
	expectedID := normalizeImageID(entry.ID)
	localID, err := imageID(cfg, entry.ID)
	if err != nil || normalizeImageID(localID) != expectedID {
		return false
	}
	for _, tag := range entry.RepoTags {
		tagID, err := imageID(cfg, tag)
		if err != nil || normalizeImageID(tagID) != expectedID {
			return false
		}
	}
	return true
}

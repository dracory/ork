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

type dockerImageStore int

const (
	dockerImageStoreUnknown dockerImageStore = iota
	dockerImageStoreClassic
	dockerImageStoreContainerd
)

// dockerStore identifies whether Docker uses the classic image store or the
// containerd-backed store. Unknown is treated conservatively as containerd by
// callers because config IDs alone cannot prove multi-platform availability.
func dockerStore(cfg types.NodeConfig) dockerImageStore {
	cmd := dockerCommand("docker info --format '{{.Driver}} {{json .DriverStatus}}'", "Inspect Docker image store")
	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return dockerImageStoreUnknown
	}
	if strings.Contains(output, "io.containerd.snapshotter.v1") {
		return dockerImageStoreContainerd
	}
	if strings.TrimSpace(output) != "" {
		return dockerImageStoreClassic
	}
	return dockerImageStoreUnknown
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

// platformParts splits os/architecture[/variant] into lowercase components
// and normalizes common architecture aliases accepted by containerd.
func platformParts(value string) (string, string, string) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(value)), "/")
	if len(parts) < 2 || len(parts) > 3 {
		return "", "", ""
	}
	osName := parts[0]
	if osName == "macos" {
		osName = "darwin"
	}
	arch := parts[1]
	switch arch {
	case "x86_64", "x86-64":
		arch = "amd64"
	case "aarch64":
		arch = "arm64"
	case "armhf":
		arch = "arm"
	case "i386":
		arch = "386"
	}
	variant := ""
	if len(parts) == 3 {
		variant = parts[2]
	}
	return osName, arch, variant
}

// platformMatches reports whether two platform specifications identify the
// same Docker platform. Docker represents the default amd64/v1, arm/v7, and
// arm64/v8 variants without a variant suffix, so those forms are equivalent.
// Other variant mismatches are treated as different platforms; callers then
// let Docker perform the operation instead of guessing compatibility rules.
func platformMatches(actual, requested string) bool {
	actualOS, actualArch, actualVariant := platformParts(actual)
	requestedOS, requestedArch, requestedVariant := platformParts(requested)
	if actualOS == "" || requestedOS == "" {
		return false
	}
	if actualOS != requestedOS || actualArch != requestedArch {
		return false
	}
	if actualArch == "amd64" {
		if actualVariant == "v1" {
			actualVariant = ""
		}
		if requestedVariant == "v1" {
			requestedVariant = ""
		}
	}
	if actualArch == "arm" {
		if actualVariant == "v7" {
			actualVariant = ""
		}
		if requestedVariant == "v7" {
			requestedVariant = ""
		}
	}
	if actualArch == "arm64" {
		if actualVariant == "v8" {
			actualVariant = ""
		}
		if requestedVariant == "v8" {
			requestedVariant = ""
		}
	}
	return requestedVariant == actualVariant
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

// archiveImageManifest describes one platform-specific manifest referenced by
// an OCI archive target.
type archiveImageManifest struct {
	Digest   string
	ConfigID string
	Platform string
	Shipped  bool
}

// archiveImageEntry describes one image or tagged image target in a docker
// save archive. ID is the classic config identity, while TargetID and
// Manifests are the OCI identities used by containerd-backed Docker stores.
type archiveImageEntry struct {
	ID                   string
	TargetID             string
	RepoTags             []string
	Platform             string
	Manifests            []archiveImageManifest
	RequiresContentCheck bool
}

// archiveConfigID derives the classic image ID from a docker save config filename.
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
	return strings.ToLower(id)
}

// readArchiveMember reads one member from a docker save archive. The `--`
// separator is required: archive metadata controls the member name, and shell
// quoting alone does not prevent tar from parsing a leading dash as an option.
func readArchiveMember(cfg types.NodeConfig, tarball, member, description string) (string, error) {
	if member == "" {
		return "", fmt.Errorf("archive member name is empty")
	}
	cmd := dockerCommand(
		fmt.Sprintf("tar -xOf %s -- %s", skills.ShellEscapeArg(tarball), skills.ShellEscapeArg(member)),
		description,
	)
	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return "", err
	}
	return output, nil
}

// dockerSaveManifestEntry is the legacy Docker compatibility entry in manifest.json.
type dockerSaveManifestEntry struct {
	Config   string   `json:"Config"`
	RepoTags []string `json:"RepoTags"`
}

// archiveImageConfig is the subset of image config metadata needed for platform matching.
type archiveImageConfig struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	Variant      string `json:"variant"`
}

// archivePlatform is the subset of an OCI platform needed for identity matching.
type archivePlatform struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	Variant      string `json:"variant"`
}

// String formats an OCI platform as os/architecture[/variant].
func (p archivePlatform) String() string {
	if p.OS == "" || p.Architecture == "" {
		return ""
	}
	platform := strings.ToLower(p.OS + "/" + p.Architecture)
	if p.Variant != "" {
		platform += "/" + strings.ToLower(p.Variant)
	}
	return platform
}

// archiveOCIDescriptor is the subset of an OCI descriptor present in image archives.
type archiveOCIDescriptor struct {
	MediaType   string            `json:"mediaType"`
	Digest      string            `json:"digest"`
	Platform    archivePlatform   `json:"platform"`
	Annotations map[string]string `json:"annotations"`
}

// archiveOCIIndex is an OCI image index or manifest list.
type archiveOCIIndex struct {
	Manifests []archiveOCIDescriptor `json:"manifests"`
}

// archiveOCIManifest is the subset of an OCI image manifest needed to match
// the compatibility metadata in docker save archives.
type archiveOCIManifest struct {
	Config archiveOCIDescriptor   `json:"config"`
	Layers []archiveOCIDescriptor `json:"layers"`
}

// normalizeDockerReference expands unqualified Docker references to the form
// used in containerd archive annotations.
func normalizeDockerReference(reference string) string {
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return ""
	}
	if !strings.Contains(reference, "/") {
		return "docker.io/library/" + reference
	}
	first := strings.SplitN(reference, "/", 2)[0]
	if first != "localhost" && !strings.ContainsAny(first, ".:") {
		return "docker.io/" + reference
	}
	return reference
}

// readArchiveConfigPlatform reads platform metadata from an image config member.
func readArchiveConfigPlatform(cfg types.NodeConfig, tarball, member string) string {
	output, err := readArchiveMember(cfg, tarball, member, "Read image archive config: "+member)
	if err != nil {
		return ""
	}
	var imageConfig archiveImageConfig
	if err := json.Unmarshal([]byte(strings.TrimSpace(output)), &imageConfig); err != nil {
		return ""
	}
	return archivePlatform{OS: imageConfig.OS, Architecture: imageConfig.Architecture, Variant: imageConfig.Variant}.String()
}

// parseLegacyArchiveEntries parses manifest.json entries and reads their
// config metadata. These entries remain necessary both for old Docker archives
// and as the config-digest fallback for classic Docker image stores.
func parseLegacyArchiveEntries(cfg types.NodeConfig, tarball string, manifest []dockerSaveManifestEntry) []archiveImageEntry {
	entries := make([]archiveImageEntry, 0, len(manifest))
	for _, item := range manifest {
		entry := archiveImageEntry{
			ID:       archiveConfigID(item.Config),
			RepoTags: item.RepoTags,
		}
		if item.Config != "" {
			entry.Platform = readArchiveConfigPlatform(cfg, tarball, item.Config)
		}
		entries = append(entries, entry)
	}
	return entries
}

// ociBlobPath converts an OCI digest into its blob path inside an image archive.
func ociBlobPath(digest string) string {
	parts := strings.SplitN(digest, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	for _, r := range parts[1] {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return ""
		}
	}
	if strings.Contains(parts[0], "/") {
		return ""
	}
	return "blobs/" + parts[0] + "/" + parts[1]
}

// listArchiveMembers returns the member names in a docker save archive.
func listArchiveMembers(cfg types.NodeConfig, tarball string) (map[string]bool, error) {
	cmd := dockerCommand("tar -tf "+skills.ShellEscapeArg(tarball), "List image archive members: "+tarball)
	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return nil, err
	}
	members := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		member := strings.TrimSpace(line)
		if member != "" {
			members[member] = true
		}
	}
	return members, nil
}

// readArchiveOCIManifest reads a platform manifest when its blob is present in
// the archive. The boolean is true only when its config and layer blobs are
// shipped too; indexes can advertise platforms whose data was never exported.
func readArchiveOCIManifest(cfg types.NodeConfig, tarball, digest string, members map[string]bool) (archiveOCIManifest, bool) {
	blobPath := ociBlobPath(digest)
	if blobPath == "" || !members[blobPath] {
		return archiveOCIManifest{}, false
	}
	output, err := readArchiveMember(cfg, tarball, blobPath, "Read OCI image manifest blob: "+digest)
	if err != nil {
		return archiveOCIManifest{}, false
	}
	var manifest archiveOCIManifest
	if err := json.Unmarshal([]byte(strings.TrimSpace(output)), &manifest); err != nil {
		return archiveOCIManifest{}, false
	}
	configPath := ociBlobPath(manifest.Config.Digest)
	if configPath == "" || !members[configPath] {
		return manifest, false
	}
	for _, layer := range manifest.Layers {
		layerPath := ociBlobPath(layer.Digest)
		if layerPath == "" || !members[layerPath] {
			return manifest, false
		}
	}
	return manifest, true
}

// isArchiveIndexMediaType reports whether a descriptor points to an OCI index
// or Docker manifest list rather than a single-platform image manifest.
func isArchiveIndexMediaType(mediaType string) bool {
	return strings.Contains(mediaType, "image.index") || strings.Contains(mediaType, "manifest.list")
}

// ancillaryArchiveDescriptor identifies attestation or subject metadata by
// explicit annotations. A missing platform alone is not enough because
// untagged image descriptors can also omit platform metadata.
func ancillaryArchiveDescriptor(descriptor archiveOCIDescriptor) bool {
	if descriptor.Annotations["io.containerd.manifest.subject"] != "" {
		return true
	}
	if descriptor.Annotations["vnd.docker.reference.type"] == "attestation-manifest" {
		return true
	}
	osName, arch, _ := platformParts(descriptor.Platform.String())
	return osName == "unknown" && arch == "unknown"
}

// archiveDescriptorManifests returns the leaf image manifests reachable from
// an OCI descriptor. Indexes can reference other indexes, so traversal is
// recursive; only leaf manifests receive config and layer completeness checks.
func archiveDescriptorManifests(cfg types.NodeConfig, tarball string, descriptor archiveOCIDescriptor, inheritedPlatform string, members map[string]bool, legacyPlatformByConfigID map[string]string, visiting map[string]bool, depth int) []archiveImageManifest {
	platform := descriptor.Platform.String()
	if platform == "" {
		platform = inheritedPlatform
	}
	if !isArchiveIndexMediaType(descriptor.MediaType) {
		ociManifest, shipped := readArchiveOCIManifest(cfg, tarball, descriptor.Digest, members)
		manifest := archiveImageManifest{
			Digest:   normalizeImageID(descriptor.Digest),
			Platform: platform,
			Shipped:  shipped,
		}
		if shipped {
			manifest.ConfigID = normalizeImageID(ociManifest.Config.Digest)
			if manifest.Platform == "" {
				manifest.Platform = legacyPlatformByConfigID[manifest.ConfigID]
			}
			if manifest.Platform == "" {
				manifest.Platform = readArchiveConfigPlatform(cfg, tarball, ociBlobPath(ociManifest.Config.Digest))
			}
		}
		return []archiveImageManifest{manifest}
	}

	unshippedIndex := []archiveImageManifest{{
		Digest:   normalizeImageID(descriptor.Digest),
		Platform: platform,
		Shipped:  false,
	}}
	if depth >= 16 || descriptor.Digest == "" || visiting[descriptor.Digest] {
		return unshippedIndex
	}
	blobPath := ociBlobPath(descriptor.Digest)
	if blobPath == "" || !members[blobPath] {
		return unshippedIndex
	}
	output, err := readArchiveMember(cfg, tarball, blobPath, "Read OCI image index blob: "+descriptor.Digest)
	if err != nil {
		return unshippedIndex
	}
	var index archiveOCIIndex
	if err := json.Unmarshal([]byte(strings.TrimSpace(output)), &index); err != nil {
		return unshippedIndex
	}

	visiting[descriptor.Digest] = true
	defer delete(visiting, descriptor.Digest)
	manifests := []archiveImageManifest{}
	for _, child := range index.Manifests {
		if ancillaryArchiveDescriptor(child) {
			continue
		}
		manifests = append(manifests, archiveDescriptorManifests(cfg, tarball, child, platform, members, legacyPlatformByConfigID, visiting, depth+1)...)
	}
	return manifests
}

// loadArchiveEntries extracts image identities from a docker save archive on
// the remote host. Modern archives are both Docker- and OCI-compatible; their
// index.json descriptors carry the manifest or index identities used by
// containerd-backed stores, while manifest.json carries the config identities
// used by classic stores.
func loadArchiveEntries(cfg types.NodeConfig, tarball string, useOCI bool) ([]archiveImageEntry, error) {
	manifestOutput, err := readArchiveMember(cfg, tarball, "manifest.json", "Read image archive manifest: "+tarball)
	if err != nil {
		return nil, fmt.Errorf("failed to read image archive manifest: %w", err)
	}

	var dockerManifest []dockerSaveManifestEntry
	if err := json.Unmarshal([]byte(strings.TrimSpace(manifestOutput)), &dockerManifest); err != nil {
		return nil, fmt.Errorf("failed to parse image archive manifest: %w", err)
	}
	legacyEntries := parseLegacyArchiveEntries(cfg, tarball, dockerManifest)
	if !useOCI {
		return legacyEntries, nil
	}

	indexOutput, err := readArchiveMember(cfg, tarball, "index.json", "Read OCI image archive index: "+tarball)
	if err != nil {
		return legacyEntries, nil
	}
	var index archiveOCIIndex
	if err := json.Unmarshal([]byte(strings.TrimSpace(indexOutput)), &index); err != nil || len(index.Manifests) == 0 {
		return legacyEntries, nil
	}

	members, err := listArchiveMembers(cfg, tarball)
	if err != nil {
		return nil, fmt.Errorf("failed to list image archive members: %w", err)
	}

	legacyPlatformByConfigID := map[string]string{}
	for _, legacyEntry := range legacyEntries {
		if legacyEntry.ID != "" && legacyEntry.Platform != "" {
			legacyPlatformByConfigID[legacyEntry.ID] = legacyEntry.Platform
		}
	}

	entries := make([]archiveImageEntry, 0, len(index.Manifests))
	for _, descriptor := range index.Manifests {
		reference := descriptor.Annotations["io.containerd.image.name"]
		if reference == "" && ancillaryArchiveDescriptor(descriptor) {
			continue
		}
		entry := archiveImageEntry{
			TargetID:             normalizeImageID(descriptor.Digest),
			Platform:             descriptor.Platform.String(),
			RequiresContentCheck: true,
		}
		if reference != "" {
			entry.RepoTags = []string{reference}
		}

		entry.Manifests = archiveDescriptorManifests(cfg, tarball, descriptor, entry.Platform, members, legacyPlatformByConfigID, map[string]bool{}, 0)
		entries = append(entries, entry)
	}

	if len(entries) == 0 {
		return legacyEntries, nil
	}
	return entries, nil
}

// archiveEntryMatchesPlatform filters archive entries for docker load's
// optional platform selection. Unknown platforms are included so the load
// itself can resolve or fail with Docker's own error.
func archiveEntryMatchesPlatform(entry archiveImageEntry, requested string) bool {
	if requested == "" {
		return true
	}
	for _, manifest := range entry.Manifests {
		if platformMatches(manifest.Platform, requested) {
			return true
		}
	}
	if len(entry.Manifests) > 0 {
		return false
	}
	if entry.Platform == "" {
		return true
	}
	return platformMatches(entry.Platform, requested)
}

// inspectImageIDs returns all directly visible content identities for a local
// image reference. On containerd-backed stores this includes the target
// descriptor digest; with a platform argument it identifies the selected
// platform-specific manifest. Older or classic stores only expose Id.
func inspectImageIDs(cfg types.NodeConfig, reference, platform string) map[string]bool {
	parts := []string{"docker", "image", "inspect"}
	if platform != "" {
		parts = append(parts, "--platform", skills.ShellEscapeArg(platform))
	}
	parts = append(parts, skills.ShellEscapeArg(reference))
	cmd := dockerCommand(strings.Join(parts, " "), "Inspect image identity: "+reference)
	output, err := ssh.Run(cfg, cmd)
	if err != nil {
		return nil
	}
	var inspected []struct {
		ID         string `json:"Id"`
		Descriptor struct {
			Digest string `json:"digest"`
		} `json:"Descriptor"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(output)), &inspected); err != nil || len(inspected) == 0 {
		return nil
	}
	ids := map[string]bool{}
	if inspected[0].ID != "" {
		ids[normalizeImageID(inspected[0].ID)] = true
	}
	if inspected[0].Descriptor.Digest != "" {
		ids[normalizeImageID(inspected[0].Descriptor.Digest)] = true
	}
	return ids
}

// imageIDSetHas compares normalized content identities.
func imageIDSetHas(ids map[string]bool, id string) bool {
	if id == "" {
		return false
	}
	return ids[normalizeImageID(id)]
}

// archiveIdentityPresentForReference reports whether required archive platform
// data is locally available through a reference. OCI target digests establish
// image identity but not content availability: containerd can retain a
// multi-platform index while only some referenced platforms are present.
func archiveIdentityPresentForReference(cfg types.NodeConfig, reference string, entry archiveImageEntry, requestedPlatform string) bool {
	defaultIDs := inspectImageIDs(cfg, reference, "")
	if len(defaultIDs) == 0 {
		return false
	}
	if !entry.RequiresContentCheck {
		return imageIDSetHas(defaultIDs, entry.ID) || imageIDSetHas(defaultIDs, entry.TargetID)
	}
	if len(entry.Manifests) == 0 {
		return false
	}

	var relevant []archiveImageManifest
	if requestedPlatform != "" {
		for _, manifest := range entry.Manifests {
			if platformMatches(manifest.Platform, requestedPlatform) {
				relevant = append(relevant, manifest)
			}
		}
		if len(relevant) == 0 {
			return false
		}
	} else {
		for _, manifest := range entry.Manifests {
			if manifest.Shipped {
				relevant = append(relevant, manifest)
			}
		}
		if len(relevant) == 0 {
			return false
		}
	}

	for _, manifest := range relevant {
		if imageIDSetHas(defaultIDs, manifest.Digest) || imageIDSetHas(defaultIDs, manifest.ConfigID) {
			continue
		}
		platformIDs := inspectImageIDs(cfg, reference, manifest.Platform)
		if !imageIDSetHas(platformIDs, manifest.Digest) && !imageIDSetHas(platformIDs, manifest.ConfigID) {
			return false
		}
	}
	return true
}

// archiveImagePresent reports whether the archive image identity is already
// available through every tag the archive would create or update.
func archiveImagePresent(cfg types.NodeConfig, entry archiveImageEntry, requestedPlatform string) bool {
	if len(entry.RepoTags) == 0 {
		references := []string{entry.TargetID, entry.ID}
		for _, manifest := range entry.Manifests {
			if manifest.ConfigID != "" {
				references = append(references, manifest.ConfigID)
			}
		}
		for _, reference := range references {
			if reference == "" {
				continue
			}
			if archiveIdentityPresentForReference(cfg, reference, entry, requestedPlatform) {
				return true
			}
		}
		return false
	}
	for _, tag := range entry.RepoTags {
		if !archiveIdentityPresentForReference(cfg, tag, entry, requestedPlatform) {
			return false
		}
	}
	return true
}

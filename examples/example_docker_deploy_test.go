package examples

import (
	"testing"

	"github.com/dracory/ork/skills/docker"
)

func TestExampleDockerDeploySkillConfiguration(t *testing.T) {
	install := docker.NewDockerInstall().SetAddDockerGroup(true)
	if install.GetID() != "docker-install" {
		t.Errorf("expected install ID docker-install, got %s", install.GetID())
	}
	if install.GetArg(docker.ArgAddDockerGroup) != "true" {
		t.Errorf("expected add-docker-group=true, got %s", install.GetArg(docker.ArgAddDockerGroup))
	}

	run := docker.NewDockerRun().
		SetName("web").
		SetImage("nginx:alpine").
		SetPorts("8080:80").
		SetRestart("unless-stopped").
		SetWait(true).
		SetWaitTimeout(30)

	if run.GetArg(docker.ArgName) != "web" {
		t.Errorf("expected container name web, got %s", run.GetArg(docker.ArgName))
	}
	if run.GetArg(docker.ArgImage) != "nginx:alpine" {
		t.Errorf("expected image nginx:alpine, got %s", run.GetArg(docker.ArgImage))
	}
	if run.GetArg(docker.ArgPorts) != "8080:80" {
		t.Errorf("expected ports 8080:80, got %s", run.GetArg(docker.ArgPorts))
	}
	if run.GetArg(docker.ArgWait) != "true" {
		t.Errorf("expected wait=true, got %s", run.GetArg(docker.ArgWait))
	}
}

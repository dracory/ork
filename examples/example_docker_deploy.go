package examples

import (
	"fmt"

	"github.com/dracory/ork"
	"github.com/dracory/ork/skills/docker"
	"github.com/dracory/ork/types"
)

// ExampleDockerDeploy demonstrates an end-to-end container deployment:
// install Docker, pull an image, run the container, and verify it is listed.
func ExampleDockerDeploy() {
	node := ork.NewNodeForHost("server.example.com").
		WithUser("ubuntu").
		WithKey("/home/user/.ssh/id_rsa")

	steps := []types.RunnableInterface{
		docker.NewDockerInstall().SetAddDockerGroup(true),
		docker.NewDockerPull().SetImage("nginx:alpine"),
		docker.NewDockerRun().
			SetName("web").
			SetImage("nginx:alpine").
			SetPorts("8080:80").
			SetRestart("unless-stopped").
			SetWait(true).
			SetWaitTimeout(30),
		docker.NewDockerPs().SetFormat("{{.Names}}\t{{.Image}}\t{{.Status}}"),
	}

	for _, step := range steps {
		result := node.Run(step).FirstResult()
		if result.Error != nil {
			fmt.Printf("%s failed: %v\n", step.GetID(), result.Error)
			return
		}
		fmt.Printf("%s: %s (changed: %v)\n", step.GetID(), result.Message, result.Changed)
	}
}

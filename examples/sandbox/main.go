// Sandbox runs a command on a file in a new sandbox.
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/hyperbrowserai/hyperbrowser-go"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	client := hyperbrowser.NewClient()

	sandbox, err := client.Sandboxes.Create(ctx, hyperbrowser.SandboxCreateParams{ImageName: "node"})
	if err != nil {
		return err
	}
	defer func() {
		if _, err := sandbox.Stop(context.WithoutCancel(ctx)); err != nil {
			log.Printf("stopping sandbox %s: %v", sandbox.ID(), err)
		}
	}()

	script := []byte(`console.log("Hello from Node " + process.version)`)
	if _, err := sandbox.Files.Write(ctx, "/tmp/hello.js", script, hyperbrowser.SandboxFileWriteParams{}); err != nil {
		return err
	}
	result, err := sandbox.Processes.Exec(ctx, hyperbrowser.SandboxExecParams{Command: "node /tmp/hello.js"})
	if err != nil {
		return err
	}
	if !result.Success() {
		return fmt.Errorf("the command failed: %s", result.Stderr)
	}
	fmt.Print(result.Stdout)
	return nil
}

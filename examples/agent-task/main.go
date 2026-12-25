// Agent-task gives a browser agent a task and waits for its answer.
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/hyperbrowserai/hyperbrowser-go"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	client := hyperbrowser.NewClient()

	task, err := client.Agents.HyperAgent.StartAndWait(ctx, hyperbrowser.HyperAgentStartParams{
		Task:     "Go to news.ycombinator.com and tell me the title of the top post.",
		MaxSteps: hyperbrowser.Int(15),
	})
	if err != nil {
		return err
	}
	// A task that failed is not a Go error.
	if task.Status != hyperbrowser.JobStatusCompleted || task.Data == nil {
		return fmt.Errorf("task %s: %s", task.Status, task.Error)
	}
	fmt.Println(task.Data.FinalResult)
	return nil
}

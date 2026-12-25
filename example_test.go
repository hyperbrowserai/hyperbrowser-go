package hyperbrowser_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/hyperbrowserai/hyperbrowser-go"
	"github.com/hyperbrowserai/hyperbrowser-go/option"
)

func ExampleNewClient() {
	// The API key comes from HYPERBROWSER_API_KEY.
	client := hyperbrowser.NewClient(
		option.WithTimeout(2*time.Minute),
		option.WithMaxRetries(0),
	)
	_ = client
}

func ExampleWebService_Fetch() {
	client := hyperbrowser.NewClient()
	page, err := client.Web.Fetch(context.Background(), hyperbrowser.WebFetchParams{
		URL: "https://example.com",
		Outputs: &hyperbrowser.WebOutputs{
			Formats: hyperbrowser.Outputs(hyperbrowser.OutputTypeMarkdown, hyperbrowser.OutputTypeLinks),
		},
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(page.Data.Markdown, page.Data.Links)
}

func ExampleSessionsService_All() {
	client := hyperbrowser.NewClient()
	params := hyperbrowser.SessionListParams{Status: hyperbrowser.SessionStatusActive}
	for session, err := range client.Sessions.All(context.Background(), params) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(session.ID)
	}
}

func ExampleError() {
	client := hyperbrowser.NewClient()
	_, err := client.Profiles.Get(context.Background(), "profile-id")
	var apiErr *hyperbrowser.Error
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		fmt.Println("no such profile")
	}
}

func ExampleSandboxProcesses_Exec() {
	ctx := context.Background()
	client := hyperbrowser.NewClient()
	sandbox, err := client.Sandboxes.Create(ctx, hyperbrowser.SandboxCreateParams{ImageName: "node"})
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _, _ = sandbox.Stop(ctx) }()

	result, err := sandbox.Processes.Exec(ctx, hyperbrowser.SandboxExecParams{Command: "node --version"})
	if err != nil {
		log.Print(err)
		return
	}
	fmt.Print(result.Stdout)
}

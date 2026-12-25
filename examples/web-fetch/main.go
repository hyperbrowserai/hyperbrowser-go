// Web-fetch reads a page as markdown and as structured data.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/hyperbrowserai/hyperbrowser-go"
	"github.com/hyperbrowserai/hyperbrowser-go/option"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	client := hyperbrowser.NewClient(option.WithTimeout(2 * time.Minute))

	page, err := client.Web.Fetch(ctx, hyperbrowser.WebFetchParams{
		URL: "https://example.com",
		Outputs: &hyperbrowser.WebOutputs{Formats: []hyperbrowser.OutputFormat{
			{Type: hyperbrowser.OutputTypeMarkdown},
			{
				Type:   hyperbrowser.OutputTypeJSON,
				Prompt: "What is this page for?",
				Schema: json.RawMessage(`{
					"type": "object",
					"properties": {"purpose": {"type": "string"}},
					"required": ["purpose"]
				}`),
			},
		}},
	})
	if err != nil {
		var apiErr *hyperbrowser.Error
		if errors.As(err, &apiErr) {
			return fmt.Errorf("fetch failed with status %d: %w", apiErr.StatusCode, err)
		}
		return err
	}
	if page.Data == nil {
		return fmt.Errorf("fetch %s: %s", page.Status, page.Error)
	}
	fmt.Println(page.Data.Markdown)
	fmt.Println(string(page.Data.JSON))
	return nil
}

// Quickstart starts a browser session, prints how to reach it and stops it.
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
	client := hyperbrowser.NewClient() // Reads HYPERBROWSER_API_KEY.

	session, err := client.Sessions.Create(ctx, hyperbrowser.SessionCreateParams{
		AcceptCookies: hyperbrowser.Bool(true),
	})
	if err != nil {
		return err
	}
	defer func() {
		// Stop the session even if ctx has ended.
		if _, err := client.Sessions.Stop(context.WithoutCancel(ctx), session.ID); err != nil {
			log.Printf("stopping session %s: %v", session.ID, err)
		}
	}()

	fmt.Println("Session:", session.ID)
	fmt.Println("Watch it live:", session.LiveURL)
	return nil
}

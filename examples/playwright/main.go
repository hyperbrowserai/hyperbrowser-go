// Playwright drives a Hyperbrowser session with playwright-go.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/mxschmitt/playwright-go"

	"github.com/hyperbrowserai/hyperbrowser-go"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) (err error) {
	// The browser runs in the cloud, so only Playwright's driver is needed.
	options := &playwright.RunOptions{SkipInstallBrowsers: true}
	if err := playwright.Install(options); err != nil {
		return err
	}
	pw, err := playwright.Run(options)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, pw.Stop()) }()

	client := hyperbrowser.NewClient()
	session, err := client.Sessions.Create(ctx, hyperbrowser.SessionCreateParams{})
	if err != nil {
		return err
	}
	defer func() {
		if _, err := client.Sessions.Stop(context.WithoutCancel(ctx), session.ID); err != nil {
			log.Printf("stopping session %s: %v", session.ID, err)
		}
	}()

	browser, err := pw.Chromium.ConnectOverCDP(session.WSEndpoint)
	if err != nil {
		return err
	}
	// Use the context that the session's settings and profile apply to.
	page, err := browser.Contexts()[0].NewPage()
	if err != nil {
		return err
	}
	if _, err := page.Goto("https://example.com"); err != nil {
		return err
	}
	title, err := page.Title()
	if err != nil {
		return err
	}
	fmt.Println("Title:", title)
	return nil
}

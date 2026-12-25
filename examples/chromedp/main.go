// Chromedp drives a Hyperbrowser session with chromedp.
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"

	"github.com/hyperbrowserai/hyperbrowser-go"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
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

	browser, cancel := remote.NewAllocator(ctx, session.WSEndpoint)
	defer cancel()
	tab, cancel := chromedp.NewContext(browser)
	defer cancel()

	if err := chromedp.Do(tab, chromedp.Navigate("https://example.com")); err != nil {
		return err
	}
	title, err := chromedp.Run(tab, chromedp.Title())
	if err != nil {
		return err
	}
	fmt.Println("Title:", title)
	return nil
}

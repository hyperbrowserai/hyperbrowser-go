//go:build integration

// Package integration tests the SDK against the live API. It needs
// HYPERBROWSER_API_KEY, for a team that has volumes and secrets enabled, and
// removes everything that it creates.
package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"

	"github.com/hyperbrowserai/hyperbrowser-go"
	"github.com/hyperbrowserai/hyperbrowser-go/option"
)

func newClient(t *testing.T) (context.Context, *hyperbrowser.Client) {
	t.Helper()
	if os.Getenv("HYPERBROWSER_API_KEY") == "" {
		t.Fatal("HYPERBROWSER_API_KEY is not set")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	t.Cleanup(cancel)
	return ctx, hyperbrowser.NewClient(option.WithTimeout(90 * time.Second))
}

func uniqueName() string {
	return fmt.Sprintf("go-sdk-test-%d", time.Now().UnixNano())
}

// cleanUp runs remove when the test ends, unless the test already did it.
func cleanUp(t *testing.T, remove func(context.Context) error) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := remove(ctx); err != nil && !isNotFound(err) {
			t.Errorf("cleaning up: %v", err)
		}
	})
}

func isNotFound(err error) bool {
	var apiErr *hyperbrowser.Error
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

func TestSession(t *testing.T) {
	ctx, client := newClient(t)
	session, err := client.Sessions.Create(ctx, hyperbrowser.SessionCreateParams{
		TimeoutMinutes: hyperbrowser.Int(3),
	})
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	cleanUp(t, func(ctx context.Context) error {
		if stopped {
			return nil
		}
		_, err := client.Sessions.Stop(ctx, session.ID)
		return err
	})
	if session.Status != hyperbrowser.SessionStatusActive || session.WSEndpoint == "" {
		t.Fatalf("session %s is %q", session.ID, session.Status)
	}

	browser, cancel := remote.NewAllocator(ctx, session.WSEndpoint)
	defer cancel()
	tab, cancel := chromedp.NewContext(browser)
	defer cancel()
	if err := chromedp.Do(tab, chromedp.Navigate("https://example.com")); err != nil {
		t.Fatal(err)
	}
	title, err := chromedp.Run(tab, chromedp.Title())
	if err != nil {
		t.Fatal(err)
	}
	if title != "Example Domain" {
		t.Errorf("title = %q", title)
	}

	if _, err := client.Sessions.Stop(ctx, session.ID); err != nil {
		t.Fatal(err)
	}
	stopped = true
	for {
		got, err := client.Sessions.Get(ctx, session.ID, hyperbrowser.SessionGetParams{})
		if err != nil {
			t.Fatal(err)
		}
		if got.Status == hyperbrowser.SessionStatusClosed {
			break
		}
		if got.Status != hyperbrowser.SessionStatusActive && got.Status != hyperbrowser.SessionStatusStopping {
			t.Fatalf("the stopped session is %q", got.Status)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("the stopped session is still %q", got.Status)
		case <-time.After(time.Second):
		}
	}
}

func TestWebFetch(t *testing.T) {
	ctx, client := newClient(t)
	page, err := client.Web.Fetch(ctx, hyperbrowser.WebFetchParams{URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Data == nil || !strings.Contains(page.Data.Markdown, "Example Domain") {
		t.Errorf("page = %s", page.RawJSON())
	}
}

func TestProfile(t *testing.T) {
	ctx, client := newClient(t)
	profile, err := client.Profiles.Create(ctx, hyperbrowser.ProfileCreateParams{Name: uniqueName()})
	if err != nil {
		t.Fatal(err)
	}
	remove := func(ctx context.Context) error {
		_, err := client.Profiles.Delete(ctx, profile.ID)
		return err
	}
	cleanUp(t, remove)
	if got, err := client.Profiles.Get(ctx, profile.ID); err != nil || got.ID != profile.ID {
		t.Errorf("get = %+v, %v", got, err)
	}
	if err := remove(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Profiles.Get(ctx, profile.ID); !isNotFound(err) {
		t.Errorf("get after delete: %v", err)
	}
}

func TestExtension(t *testing.T) {
	ctx, client := newClient(t)
	var archive bytes.Buffer
	files := zip.NewWriter(&archive)
	manifest, err := files.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manifest.Write([]byte(`{"manifest_version":3,"name":"Go SDK test","version":"1.0"}`)); err != nil {
		t.Fatal(err)
	}
	if err := files.Close(); err != nil {
		t.Fatal(err)
	}

	extension, err := client.Extensions.Create(ctx, hyperbrowser.ExtensionCreateParams{
		File: &archive, FileName: "extension.zip", Name: uniqueName(),
	})
	if err != nil {
		t.Fatal(err)
	}
	remove := func(ctx context.Context) error {
		_, err := client.Extensions.Delete(ctx, extension.ID)
		return err
	}
	cleanUp(t, remove)
	if got, err := client.Extensions.Get(ctx, extension.ID); err != nil || got.ID != extension.ID {
		t.Errorf("get = %+v, %v", got, err)
	}
	if err := remove(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Extensions.Get(ctx, extension.ID); !isNotFound(err) {
		t.Errorf("get after delete: %v", err)
	}
}

func TestVolume(t *testing.T) {
	ctx, client := newClient(t)
	volume, err := client.Volumes.Create(ctx, hyperbrowser.VolumeCreateParams{Name: uniqueName()})
	if err != nil {
		t.Fatal(err)
	}
	remove := func(ctx context.Context) error {
		_, err := client.Volumes.Delete(ctx, volume.ID)
		return err
	}
	cleanUp(t, remove)
	if got, err := client.Volumes.Get(ctx, volume.ID); err != nil || got.ID != volume.ID {
		t.Errorf("get = %+v, %v", got, err)
	}
	if err := remove(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Volumes.Get(ctx, volume.ID); !isNotFound(err) {
		t.Errorf("get after delete: %v", err)
	}
}

func newSandbox(ctx context.Context, t *testing.T, client *hyperbrowser.Client) *hyperbrowser.Sandbox {
	t.Helper()
	sandbox, err := client.Sandboxes.Create(ctx, hyperbrowser.SandboxCreateParams{
		ImageName: "node", TimeoutMinutes: hyperbrowser.Int(5),
	})
	if err != nil {
		t.Fatal(err)
	}
	cleanUp(t, func(ctx context.Context) error {
		_, err := sandbox.Stop(ctx)
		return err
	})
	return sandbox
}

func TestSandbox(t *testing.T) {
	ctx, client := newClient(t)
	sandbox := newSandbox(ctx, t, client)
	const path, text = "/tmp/go-sdk-test.txt", "hello from Go"
	if _, err := sandbox.Files.Write(ctx, path, []byte(text), hyperbrowser.SandboxFileWriteParams{}); err != nil {
		t.Fatal(err)
	}
	if file, err := sandbox.Files.Read(ctx, path, hyperbrowser.SandboxFileReadParams{}); err != nil {
		t.Error(err)
	} else if string(file.Data) != text {
		t.Errorf("file = %q", file.Data)
	}
	result, err := sandbox.Exec(ctx, hyperbrowser.SandboxExecParams{Command: "cat " + path})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Success() || result.Stdout != text {
		t.Errorf("result = %+v", result)
	}
}

// TestSecret proves that the server can decrypt what the SDK encrypted, by
// comparing the value inside a sandbox.
func TestSecret(t *testing.T) {
	ctx, client := newClient(t)
	name, value := uniqueName(), uniqueName()
	cleanUp(t, func(ctx context.Context) error {
		_, err := client.Secrets.Delete(ctx, name)
		return err
	})
	if _, err := client.Secrets.Create(ctx, hyperbrowser.SecretCreateParams{Name: name, Value: []byte(value)}); err != nil {
		t.Fatal(err)
	}
	result, err := newSandbox(ctx, t, client).Exec(ctx, hyperbrowser.SandboxExecParams{
		Command: `test "$GO_SDK_TEST" = ` + value,
		Secrets: map[string]hyperbrowser.SecretReference{"GO_SDK_TEST": hyperbrowser.SecretRef(name)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Success() {
		t.Errorf("the command did not get the secret's value: %+v", result)
	}
}

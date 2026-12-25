# Hyperbrowser Go SDK

The Go client for [Hyperbrowser](https://www.hyperbrowser.ai), which gives AI
agents and automation cloud browsers, sandboxes, web data APIs and browser
agents.

## Install

```bash
go get github.com/hyperbrowserai/hyperbrowser-go
```

It needs Go 1.24 or newer.

## Get started

Create an API key in the [dashboard](https://app.hyperbrowser.ai) and set it as
`HYPERBROWSER_API_KEY`.

```go
client := hyperbrowser.NewClient()

page, err := client.Web.Fetch(ctx, hyperbrowser.WebFetchParams{
	URL: "https://example.com",
})
if err != nil {
	return err
}
fmt.Println(page.Data.Markdown)
```

To drive a browser yourself, create a session and connect to its
`WSEndpoint`, here with [chromedp](https://github.com/chromedp/chromedp):

```go
session, err := client.Sessions.Create(ctx, hyperbrowser.SessionCreateParams{})
if err != nil {
	return err
}
defer client.Sessions.Stop(context.WithoutCancel(ctx), session.ID)

browser, cancel := remote.NewAllocator(ctx, session.WSEndpoint)
defer cancel()
tab, cancel := chromedp.NewContext(browser)
defer cancel()

err = chromedp.Do(tab, chromedp.Navigate("https://example.com"))
```

The [examples](examples) are complete programs: a
[quickstart](examples/quickstart/main.go), [chromedp](examples/chromedp/main.go),
[Playwright](examples/playwright/main.go), a [web fetch](examples/web-fetch/main.go)
with structured data, an [agent task](examples/agent-task/main.go) and a
[sandbox](examples/sandbox/main.go).

```bash
cd examples && go run ./quickstart
```

## How it works

**Optional fields.** A field that you leave at its zero value is not sent. The
fields where zero means something are pointers: set them with
`hyperbrowser.Bool`, `Int`, `Float`, `String` and `Ptr`.

**Errors.** Every method returns a `*hyperbrowser.Error` when it fails.

```go
var apiErr *hyperbrowser.Error
if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
	// ...
}
```

**Lists.** `List` returns one page. `All` goes through every page.

```go
for session, err := range client.Sessions.All(ctx, hyperbrowser.SessionListParams{}) {
	if err != nil {
		return err
	}
	fmt.Println(session.ID)
}
```

**Jobs.** `Start` returns a job at once. `StartAndWait` polls it and returns the
result. A job that ran and failed is not a Go error: check its `Status`.

**Contexts.** Ending the context stops a request and any polling. It does not
stop the session, job or command on the server.

**Timeouts and retries.** Each request may take 30 seconds. GET requests are
retried up to two times after a rate limit, a gateway error or a lost
connection. Other requests are never repeated. Change both for a client with
the `option` package:

```go
client := hyperbrowser.NewClient(
	option.WithTimeout(2*time.Minute),
	option.WithMaxRetries(0),
)
```

**New API fields.** Each response has `RawJSON`, which returns the API's own
answer, including fields that this version does not know.

## Sandboxes

```go
sandbox, err := client.Sandboxes.Create(ctx, hyperbrowser.SandboxCreateParams{ImageName: "node"})
if err != nil {
	return err
}
defer sandbox.Stop(context.WithoutCancel(ctx))

result, err := sandbox.Processes.Exec(ctx, hyperbrowser.SandboxExecParams{Command: "node --version"})
if err != nil {
	return err
}
fmt.Print(result.Stdout)
```

`sandbox/terminal` attaches to an interactive terminal, and `sandbox/filewatch`
follows file changes. These two packages use one WebSocket library. The rest of
the SDK uses only the standard library.

Building sandbox images is not supported yet. Use the
[Node](https://github.com/hyperbrowserai/node-sdk) or
[Python](https://github.com/hyperbrowserai/python-sdk) SDK for that.

## Support

The SDK is below version 1.0.0: a minor release can contain breaking changes,
which the [changelog](CHANGELOG.md) lists, and a patch release does not. Fixes go
into the newest release only.

Read the [documentation](https://www.hyperbrowser.ai/docs) for what the platform
can do, and [open an issue](https://github.com/hyperbrowserai/hyperbrowser-go/issues)
if something here does not work.

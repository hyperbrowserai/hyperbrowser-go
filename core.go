package hyperbrowser

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/hyperbrowserai/hyperbrowser-go/internal/transport"
)

const apiKeyHeader = "X-Api-Key"

// core is what every service shares.
type core struct {
	transport  *transport.Transport
	httpClient *http.Client
	baseURL    string
	apiKey     string
	// configErr is why no call can work, reported by the first one.
	configErr *Error
	// now and sleep are the clock for polling. Tests replace them.
	now   func() time.Time
	sleep func(context.Context, time.Duration) error
}

// path is an API path built from trusted text and escaped IDs.
type path struct {
	value string
	err   error
}

// pathf fills each %s with an escaped path segment.
func pathf(format string, segments ...string) path {
	escaped := make([]any, len(segments))
	for i, segment := range segments {
		if strings.TrimSpace(segment) == "" {
			return path{err: invalidRequest("an ID is empty in the path %s", format)}
		}
		// These would change which path the server sees.
		if segment == "." || segment == ".." {
			return path{err: invalidRequest("%q is not a valid ID", segment)}
		}
		escaped[i] = url.PathEscape(segment)
	}
	return path{value: fmt.Sprintf(format, escaped...)}
}

// call holds the uncommon parts of a request.
type call struct {
	query      any
	body       any
	minTimeout time.Duration
	// stream replaces body with data sent as it is read.
	stream      io.Reader
	contentType string
	// url replaces the API host and path.
	url string
}

// send calls the API and returns the raw response body.
func (c *core) send(ctx context.Context, method string, p path, in call) ([]byte, error) {
	if c.configErr != nil {
		return nil, c.configErr
	}
	if p.err != nil {
		return nil, p.err
	}
	target := in.url
	if target == "" {
		target = c.baseURL + "/api" + p.value
	}
	response, err := c.transport.Do(ctx, &transport.Request{
		Service:     ServiceControl,
		Method:      method,
		URL:         target,
		Query:       encodeQuery(in.query),
		Header:      http.Header{apiKeyHeader: {c.apiKey}},
		Body:        in.body,
		Stream:      in.stream,
		ContentType: in.contentType,
		MinTimeout:  in.minTimeout,
	})
	if err != nil {
		return nil, err
	}
	return response.Body, nil
}

// request calls the API and decodes the response into a T.
func request[T any](ctx context.Context, c *core, method string, p path, in call) (*T, error) {
	body, err := c.send(ctx, method, p, in)
	if err != nil {
		return nil, err
	}
	return decode[T](body, ServiceControl, method, p.value)
}

func get[T any](ctx context.Context, c *core, p path, query any) (*T, error) {
	return request[T](ctx, c, http.MethodGet, p, call{query: query})
}

func post[T any](ctx context.Context, c *core, p path, body any) (*T, error) {
	return request[T](ctx, c, http.MethodPost, p, call{body: body})
}

func put[T any](ctx context.Context, c *core, p path, body any) (*T, error) {
	return request[T](ctx, c, http.MethodPut, p, call{body: body})
}

func patch[T any](ctx context.Context, c *core, p path, body any) (*T, error) {
	return request[T](ctx, c, http.MethodPatch, p, call{body: body})
}

func del[T any](ctx context.Context, c *core, p path, body any) (*T, error) {
	return request[T](ctx, c, http.MethodDelete, p, call{body: body})
}

// decode reads a response body. An empty body is a zero T.
func decode[T any](body []byte, service Service, method, requestPath string) (*T, error) {
	result := new(T)
	if len(body) > 0 {
		if err := json.Unmarshal(body, result); err != nil {
			return nil, &Error{
				Code:    "invalid_response",
				Message: "decode response: " + err.Error(),
				Service: service,
				Method:  method,
				Path:    requestPath,
				Err:     err,
			}
		}
	}
	if holder, ok := any(result).(interface{ setRaw([]byte) }); ok {
		holder.setRaw(body)
	}
	return result, nil
}

// response is embedded in every top-level response type.
type response struct {
	raw json.RawMessage
}

// RawJSON returns the response exactly as the API sent it, which includes
// fields this version of the SDK does not know.
func (r response) RawJSON() string { return string(r.raw) }

func (r *response) setRaw(raw []byte) { r.raw = raw }

// encodeQuery turns a params struct into a query using its `query` tags. A
// slice becomes one parameter per element.
func encodeQuery(params any) url.Values {
	if params == nil {
		return nil
	}
	values := url.Values{}
	v := reflect.ValueOf(params)
	for i := range v.NumField() {
		name := v.Type().Field(i).Tag.Get("query")
		if name == "" {
			continue
		}
		field := v.Field(i)
		if field.IsZero() {
			continue
		}
		if field.Kind() == reflect.Pointer {
			field = field.Elem()
		}
		if field.Kind() == reflect.Slice {
			for j := range field.Len() {
				values.Add(name, queryValue(field.Index(j)))
			}
			continue
		}
		values.Set(name, queryValue(field))
	}
	return values
}

func queryValue(v reflect.Value) string {
	switch v.Kind() {
	case reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case reflect.Int, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', -1, 64)
	default:
		return v.String()
	}
}

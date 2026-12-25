package hyperbrowser

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// String returns a pointer to v, for optional params fields.
func String(v string) *string { return &v }

// Bool returns a pointer to v, for optional params fields.
func Bool(v bool) *bool { return &v }

// Int returns a pointer to v, for optional params fields.
func Int(v int) *int { return &v }

// Float returns a pointer to v, for optional params fields.
func Float(v float64) *float64 { return &v }

// Ptr returns a pointer to v, for optional params fields of any other type.
func Ptr[T any](v T) *T { return &v }

// BasicResponse reports whether a request succeeded.
type BasicResponse struct {
	response
	Success bool `json:"success"`
}

// Timestamp is a moment in milliseconds since the Unix epoch.
type Timestamp int64

// Time converts t to a time.Time.
func (t Timestamp) Time() time.Time { return time.UnixMilli(int64(t)) }

// UnmarshalJSON accepts a number or a numeric string, since the API sends both.
func (t *Timestamp) UnmarshalJSON(data []byte) error {
	value, err := parseInteger(data)
	*t = Timestamp(value)
	return err
}

// ByteCount is an amount of data in bytes.
type ByteCount int64

// UnmarshalJSON accepts a number or a numeric string, since the API sends both.
func (b *ByteCount) UnmarshalJSON(data []byte) error {
	value, err := parseInteger(data)
	*b = ByteCount(value)
	return err
}

// Credits is an amount of credits.
type Credits float64

// UnmarshalJSON accepts a number or a numeric string, since the API sends both.
func (c *Credits) UnmarshalJSON(data []byte) error {
	value, err := strconv.ParseFloat(strings.Trim(string(data), `"`), 64)
	if err != nil {
		return fmt.Errorf("%s is not a number", data)
	}
	*c = Credits(value)
	return nil
}

func parseInteger(data []byte) (int64, error) {
	text := string(bytes.TrimSpace(data))
	if text == "null" || text == `""` {
		return 0, nil
	}
	if text[0] == '"' {
		if err := json.Unmarshal(data, &text); err != nil {
			return 0, err
		}
	}
	if value, err := strconv.ParseInt(text, 10, 64); err == nil {
		return value, nil
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a number", text)
	}
	return int64(value), nil
}

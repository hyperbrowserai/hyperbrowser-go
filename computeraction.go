package hyperbrowser

import (
	"context"
	"net/http"
	"time"
)

// ComputerActionService controls a browser session's desktop: the mouse, the
// keyboard and the screen. Each method takes the session returned by
// Sessions.Create or Sessions.Get.
type ComputerActionService struct{ core *core }

// ComputerActionType names a desktop action.
type ComputerActionType string

const (
	ComputerActionTypeClick            ComputerActionType = "click"
	ComputerActionTypeDrag             ComputerActionType = "drag"
	ComputerActionTypeHoldKey          ComputerActionType = "hold_key"
	ComputerActionTypeMouseDown        ComputerActionType = "mouse_down"
	ComputerActionTypeMouseUp          ComputerActionType = "mouse_up"
	ComputerActionTypePressKeys        ComputerActionType = "press_keys"
	ComputerActionTypeMoveMouse        ComputerActionType = "move_mouse"
	ComputerActionTypeScreenshot       ComputerActionType = "screenshot"
	ComputerActionTypeCursorPosition   ComputerActionType = "cursor_position"
	ComputerActionTypeScroll           ComputerActionType = "scroll"
	ComputerActionTypeTypeText         ComputerActionType = "type_text"
	ComputerActionTypeGetClipboardText ComputerActionType = "get_clipboard_text"
	ComputerActionTypePutSelectionText ComputerActionType = "put_selection_text"
	ComputerActionTypeListWindows      ComputerActionType = "list_windows"
)

// MouseButton is a mouse button.
type MouseButton string

const (
	MouseButtonLeft    MouseButton = "left"
	MouseButtonRight   MouseButton = "right"
	MouseButtonMiddle  MouseButton = "middle"
	MouseButtonBack    MouseButton = "back"
	MouseButtonForward MouseButton = "forward"
	MouseButtonWheel   MouseButton = "wheel"
)

// Coordinate is a point on the screen in pixels.
type Coordinate struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// ComputerActionParams is any desktop action. The named methods, such as
// Click, are easier to use; Execute takes this directly.
type ComputerActionParams struct {
	Action ComputerActionType `json:"action"`
	// X and Y place a click, a mouse move or a scroll. A click or scroll
	// without them happens at the cursor.
	X         *int        `json:"x,omitzero"`
	Y         *int        `json:"y,omitzero"`
	Button    MouseButton `json:"button,omitzero"`
	NumClicks *int        `json:"numClicks,omitzero"`
	// Path is the points a drag goes through.
	Path []Coordinate `json:"path,omitzero"`
	// ScrollX and ScrollY are distances. Positive ones go right and down.
	ScrollX *int `json:"scrollX,omitzero"`
	ScrollY *int `json:"scrollY,omitzero"`
	// Keys are pressed together, or held during a click, drag or scroll.
	Keys []string `json:"keys,omitzero"`
	// Key is held for Duration seconds.
	Key      string   `json:"key,omitzero"`
	Duration *float64 `json:"duration,omitzero"`
	Text     *string  `json:"text,omitzero"`
	// ReturnScreenshot adds a screenshot taken after the action.
	ReturnScreenshot *bool `json:"returnScreenshot,omitzero"`
}

// ComputerActionWindow is a window on the desktop.
type ComputerActionWindow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

// ComputerActionData is what an action returned. Which fields are set depends
// on the action.
type ComputerActionData struct {
	// X and Y answer CursorPosition.
	X *int `json:"x"`
	Y *int `json:"y"`
	// ClipboardText answers GetClipboardText.
	ClipboardText string `json:"clipboardText"`
	// ActiveWindowID and Windows answer ListWindows.
	ActiveWindowID string                 `json:"activeWindowId"`
	Windows        []ComputerActionWindow `json:"windows"`
}

// ComputerActionResponse is the outcome of an action. An action that failed on
// the desktop has Success false and an Error, and no Go error.
type ComputerActionResponse struct {
	response
	Success bool `json:"success"`
	// Screenshot is a base64-encoded image.
	Screenshot string              `json:"screenshot"`
	Data       *ComputerActionData `json:"data"`
	Error      string              `json:"error"`
	Message    string              `json:"message"`
}

// Execute runs any desktop action.
func (s *ComputerActionService) Execute(
	ctx context.Context, session *SessionDetail, params ComputerActionParams,
) (*ComputerActionResponse, error) {
	if session == nil || session.ComputerActionEndpoint == "" {
		return nil, invalidRequest("this session has no computer action endpoint")
	}
	return request[ComputerActionResponse](ctx, s.core, http.MethodPost, path{}, call{
		url:  session.ComputerActionEndpoint,
		body: params,
	})
}

// ExecuteByID is Execute for a session known only by its ID. It fetches the
// session first, so prefer Execute for more than one action.
func (s *ComputerActionService) ExecuteByID(
	ctx context.Context, sessionID string, params ComputerActionParams,
) (*ComputerActionResponse, error) {
	session, err := get[SessionDetail](ctx, s.core, pathf("/session/%s", sessionID), nil)
	if err != nil {
		return nil, err
	}
	return s.Execute(ctx, session, params)
}

// ComputerActionClickParams describes a click. Without X and Y it happens at
// the cursor.
type ComputerActionClickParams struct {
	X, Y *int
	// Button defaults to the left one.
	Button MouseButton
	// NumClicks defaults to 1.
	NumClicks int
	// Keys are held during the click.
	Keys             []string
	ReturnScreenshot bool
}

// Click clicks the mouse.
func (s *ComputerActionService) Click(
	ctx context.Context, session *SessionDetail, params ComputerActionClickParams,
) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{
		Action: ComputerActionTypeClick, X: params.X, Y: params.Y,
		Button: buttonOrLeft(params.Button), NumClicks: Int(max(params.NumClicks, 1)),
		Keys: params.Keys, ReturnScreenshot: &params.ReturnScreenshot,
	})
}

func buttonOrLeft(button MouseButton) MouseButton {
	if button == "" {
		return MouseButtonLeft
	}
	return button
}

// ComputerActionOptions apply to every simple action.
type ComputerActionOptions struct {
	// ReturnScreenshot adds a screenshot taken after the action.
	ReturnScreenshot bool
}

// MoveMouse moves the cursor.
func (s *ComputerActionService) MoveMouse(
	ctx context.Context, session *SessionDetail, x, y int, options ComputerActionOptions,
) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{
		Action: ComputerActionTypeMoveMouse, X: &x, Y: &y, ReturnScreenshot: &options.ReturnScreenshot,
	})
}

// MouseDown presses a button at the cursor and leaves it down.
func (s *ComputerActionService) MouseDown(
	ctx context.Context, session *SessionDetail, button MouseButton, options ComputerActionOptions,
) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{
		Action: ComputerActionTypeMouseDown, Button: buttonOrLeft(button), ReturnScreenshot: &options.ReturnScreenshot,
	})
}

// MouseUp releases a button at the cursor.
func (s *ComputerActionService) MouseUp(
	ctx context.Context, session *SessionDetail, button MouseButton, options ComputerActionOptions,
) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{
		Action: ComputerActionTypeMouseUp, Button: buttonOrLeft(button), ReturnScreenshot: &options.ReturnScreenshot,
	})
}

// ComputerActionDragParams describes a drag.
type ComputerActionDragParams struct {
	// Path is the points to go through, at least the start and the end.
	Path []Coordinate
	// Keys are held during the drag.
	Keys             []string
	ReturnScreenshot bool
}

// Drag presses the left button, follows a path and releases it.
func (s *ComputerActionService) Drag(
	ctx context.Context, session *SessionDetail, params ComputerActionDragParams,
) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{
		Action: ComputerActionTypeDrag, Path: params.Path, Keys: params.Keys, ReturnScreenshot: &params.ReturnScreenshot,
	})
}

// ComputerActionScrollParams describes a scroll. Without X and Y it happens at
// the cursor.
type ComputerActionScrollParams struct {
	X, Y *int
	// ScrollX and ScrollY are distances. Positive ones go right and down.
	ScrollX, ScrollY int
	// Keys are held during the scroll.
	Keys             []string
	ReturnScreenshot bool
}

// Scroll turns the mouse wheel.
func (s *ComputerActionService) Scroll(
	ctx context.Context, session *SessionDetail, params ComputerActionScrollParams,
) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{
		Action: ComputerActionTypeScroll, X: params.X, Y: params.Y,
		ScrollX: &params.ScrollX, ScrollY: &params.ScrollY,
		Keys: params.Keys, ReturnScreenshot: &params.ReturnScreenshot,
	})
}

// TypeText types text at the focus.
func (s *ComputerActionService) TypeText(
	ctx context.Context, session *SessionDetail, text string, options ComputerActionOptions,
) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{
		Action: ComputerActionTypeTypeText, Text: &text, ReturnScreenshot: &options.ReturnScreenshot,
	})
}

// PressKeys presses keys together, named as in xdotool: "Control_L" and "a".
func (s *ComputerActionService) PressKeys(
	ctx context.Context, session *SessionDetail, keys []string, options ComputerActionOptions,
) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{
		Action: ComputerActionTypePressKeys, Keys: keys, ReturnScreenshot: &options.ReturnScreenshot,
	})
}

// HoldKey holds a key down and releases it.
func (s *ComputerActionService) HoldKey(
	ctx context.Context, session *SessionDetail, key string, duration time.Duration, options ComputerActionOptions,
) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{
		Action: ComputerActionTypeHoldKey, Key: key, Duration: Float(duration.Seconds()), ReturnScreenshot: &options.ReturnScreenshot,
	})
}

// Screenshot captures the desktop.
func (s *ComputerActionService) Screenshot(ctx context.Context, session *SessionDetail) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{Action: ComputerActionTypeScreenshot})
}

// CursorPosition returns where the cursor is, in Data.X and Data.Y.
func (s *ComputerActionService) CursorPosition(
	ctx context.Context, session *SessionDetail, options ComputerActionOptions,
) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{
		Action: ComputerActionTypeCursorPosition, ReturnScreenshot: &options.ReturnScreenshot,
	})
}

// GetClipboardText returns the clipboard, in Data.ClipboardText.
func (s *ComputerActionService) GetClipboardText(
	ctx context.Context, session *SessionDetail, options ComputerActionOptions,
) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{
		Action: ComputerActionTypeGetClipboardText, ReturnScreenshot: &options.ReturnScreenshot,
	})
}

// PutSelectionText replaces the selected text.
func (s *ComputerActionService) PutSelectionText(
	ctx context.Context, session *SessionDetail, text string, options ComputerActionOptions,
) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{
		Action: ComputerActionTypePutSelectionText, Text: &text, ReturnScreenshot: &options.ReturnScreenshot,
	})
}

// ListWindows returns the open windows, in Data.Windows.
func (s *ComputerActionService) ListWindows(
	ctx context.Context, session *SessionDetail, options ComputerActionOptions,
) (*ComputerActionResponse, error) {
	return s.Execute(ctx, session, ComputerActionParams{
		Action: ComputerActionTypeListWindows, ReturnScreenshot: &options.ReturnScreenshot,
	})
}

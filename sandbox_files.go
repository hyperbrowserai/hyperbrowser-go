package hyperbrowser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
)

// SandboxFiles works with a sandbox's files.
type SandboxFiles struct {
	sandbox *Sandbox
	runAs   string
}

// WithRunAs returns a SandboxFiles that works as another user, such as "root".
func (s *SandboxFiles) WithRunAs(user string) *SandboxFiles {
	return &SandboxFiles{sandbox: s.sandbox, runAs: strings.TrimSpace(user)}
}

// SandboxFileType is the kind of a directory entry.
type SandboxFileType string

const (
	SandboxFileTypeFile SandboxFileType = "file"
	SandboxFileTypeDir  SandboxFileType = "dir"
)

// UnmarshalJSON accepts the runtime's other names.
func (t *SandboxFileType) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err != nil {
		return err
	}
	switch name {
	case "":
		*t = ""
	case "dir", "directory":
		*t = SandboxFileTypeDir
	default:
		*t = SandboxFileTypeFile
	}
	return nil
}

// SandboxFileInfo describes a file or directory.
type SandboxFileInfo struct {
	Path string          `json:"path"`
	Name string          `json:"name"`
	Type SandboxFileType `json:"type"`
	Size int64           `json:"size"`
	Mode uint32          `json:"mode"`
	// Permissions is Mode as text, such as "-rw-r--r--".
	Permissions   string    `json:"permissions"`
	Owner         string    `json:"owner"`
	Group         string    `json:"group"`
	ModifiedTime  Timestamp `json:"modifiedTime"`
	SymlinkTarget string    `json:"symlinkTarget"`
}

type filePathQuery struct {
	Path  string `query:"path"`
	Depth int    `query:"depth"`
	RunAs string `query:"runAs"`
}

func fileRequest[T any](ctx context.Context, s *SandboxFiles, action string, body any) (*T, error) {
	return runtimeRequest[T](ctx, s.sandbox, http.MethodPost, pathf("/sandbox/files/"+action), call{body: body})
}

// Stat describes a file or directory.
func (s *SandboxFiles) Stat(ctx context.Context, path string) (*SandboxFileInfo, error) {
	type wrapper struct {
		File SandboxFileInfo `json:"file"`
	}
	result, err := runtimeRequest[wrapper](ctx, s.sandbox, http.MethodGet, pathf("/sandbox/files/stat"),
		call{query: filePathQuery{Path: path, RunAs: s.runAs}})
	if err != nil {
		return nil, err
	}
	return &result.File, nil
}

var notFoundMessage = regexp.MustCompile(`(?i)not found|no such file|does not exist`)

// Exists reports whether a path exists.
func (s *SandboxFiles) Exists(ctx context.Context, path string) (bool, error) {
	_, err := s.Stat(ctx, path)
	if err == nil {
		return true, nil
	}
	var apiErr *Error
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusNotFound ||
		apiErr.StatusCode == http.StatusBadRequest && notFoundMessage.MatchString(apiErr.Message)) {
		return false, nil
	}
	return false, err
}

// SandboxFileListParams are options for SandboxFiles.List.
type SandboxFileListParams struct {
	// Depth is how many levels of directories to list. It defaults to 1.
	Depth int
}

// List returns what is in a directory.
func (s *SandboxFiles) List(ctx context.Context, path string, params SandboxFileListParams) ([]SandboxFileInfo, error) {
	if params.Depth < 0 {
		return nil, invalidRequest("Depth must not be negative")
	}
	type wrapper struct {
		Entries []SandboxFileInfo `json:"entries"`
	}
	result, err := runtimeRequest[wrapper](ctx, s.sandbox, http.MethodGet, pathf("/sandbox/files"),
		call{query: filePathQuery{Path: path, Depth: max(params.Depth, 1), RunAs: s.runAs}})
	if err != nil {
		return nil, err
	}
	return result.Entries, nil
}

// SandboxFileReadParams selects a part of a file.
type SandboxFileReadParams struct {
	// Offset is how many bytes to skip.
	Offset int64
	// Length is how many bytes to read at most. Zero reads to the end.
	Length int64
}

// SandboxFileContent is a file, or a part of one.
type SandboxFileContent struct {
	Data []byte
	// Truncated reports that the file goes on after Data.
	Truncated   bool
	ContentType string
}

// Read returns the contents of a small file. The sandbox limits how much it
// returns, 10 MiB by default: check Truncated, or use Download.
func (s *SandboxFiles) Read(ctx context.Context, path string, params SandboxFileReadParams) (*SandboxFileContent, error) {
	type body struct {
		Path     string `json:"path"`
		Offset   int64  `json:"offset,omitzero"`
		Length   int64  `json:"length,omitzero"`
		Encoding string `json:"encoding"`
		RunAs    string `json:"runAs,omitzero"`
	}
	type content struct {
		Content     string `json:"content"`
		Encoding    string `json:"encoding"`
		Truncated   bool   `json:"truncated"`
		ContentType string `json:"contentType"`
	}
	result, err := fileRequest[content](ctx, s, "read", body{path, params.Offset, params.Length, "base64", s.runAs})
	if err != nil {
		return nil, err
	}
	data := []byte(result.Content)
	if result.Encoding != "utf8" {
		if data, err = base64.StdEncoding.DecodeString(result.Content); err != nil {
			return nil, &Error{
				Code: "invalid_response", Service: ServiceRuntime, Method: http.MethodPost, Path: "/sandbox/files/read",
				Message: "the file's contents are not valid base64", Err: err,
			}
		}
	}
	return &SandboxFileContent{Data: data, Truncated: result.Truncated, ContentType: result.ContentType}, nil
}

// SandboxFileWriteEntry is one file for SandboxFiles.WriteFiles.
type SandboxFileWriteEntry struct {
	Path string
	Data []byte
	// Append adds to the file instead of replacing it.
	Append bool
	// Mode sets the permissions, such as "600".
	Mode string
}

// SandboxFileWriteInfo is a file that was written.
type SandboxFileWriteInfo struct {
	Path string          `json:"path"`
	Name string          `json:"name"`
	Type SandboxFileType `json:"type"`
}

type fileWriteBody struct {
	Path string `json:"path"`
	// Data is encoded as base64.
	Data     []byte `json:"data"`
	Encoding string `json:"encoding"`
	Append   bool   `json:"append,omitzero"`
	Mode     string `json:"mode,omitzero"`
}

// SandboxFileWriteParams are options for SandboxFiles.Write.
type SandboxFileWriteParams struct {
	// Append adds to the file instead of replacing it.
	Append bool
	// Mode sets the permissions, such as "600".
	Mode string
}

// Write writes a small file. Use Upload for a large one.
func (s *SandboxFiles) Write(
	ctx context.Context, path string, data []byte, params SandboxFileWriteParams,
) (*SandboxFileWriteInfo, error) {
	files, err := s.WriteFiles(ctx, []SandboxFileWriteEntry{{Path: path, Data: data, Append: params.Append, Mode: params.Mode}})
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, &Error{
			Code: "invalid_response", Service: ServiceRuntime, Method: http.MethodPost, Path: "/sandbox/files/write",
			Message: "the sandbox did not confirm the write",
		}
	}
	return &files[0], nil
}

// WriteFiles writes several small files in one request.
func (s *SandboxFiles) WriteFiles(ctx context.Context, files []SandboxFileWriteEntry) ([]SandboxFileWriteInfo, error) {
	type body struct {
		Files []fileWriteBody `json:"files"`
		RunAs string          `json:"runAs,omitzero"`
	}
	type wrapper struct {
		Files []SandboxFileWriteInfo `json:"files"`
	}
	if len(files) == 0 {
		return nil, nil
	}
	in := body{RunAs: s.runAs}
	for _, file := range files {
		if file.Path == "" {
			return nil, invalidRequest("every file needs a Path")
		}
		data := file.Data
		if data == nil {
			// nil is encoded as null.
			data = []byte{}
		}
		in.Files = append(in.Files, fileWriteBody{file.Path, data, "base64", file.Append, file.Mode})
	}
	result, err := fileRequest[wrapper](ctx, s, "write", in)
	if err != nil {
		return nil, err
	}
	return result.Files, nil
}

// SandboxFileUploadResponse is a file that was uploaded.
type SandboxFileUploadResponse struct {
	response
	Path         string `json:"path"`
	BytesWritten int64  `json:"bytesWritten"`
}

// Upload writes a file from data, which is sent as it is read. The client's
// timeout applies to a pause in the upload, not to all of it. When ctx ends, the
// call returns even if a Read of data is stuck, but a goroutine keeps waiting
// for that Read.
func (s *SandboxFiles) Upload(ctx context.Context, path string, data io.Reader) (*SandboxFileUploadResponse, error) {
	stream, err := s.sandbox.runtimeOpen(ctx, http.MethodPut, pathf("/sandbox/files/upload"), call{
		query:       filePathQuery{Path: path, RunAs: s.runAs},
		stream:      data,
		contentType: "application/octet-stream",
	}, "", s.sandbox.core.transport.Timeout)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	body, err := io.ReadAll(stream)
	if err != nil {
		return nil, err
	}
	return decode[SandboxFileUploadResponse](body, ServiceRuntime, http.MethodPut, "/sandbox/files/upload")
}

// readerLength returns how much a reader still holds, when that is known.
func readerLength(r io.Reader) (int64, bool) {
	switch r := r.(type) {
	case interface{ Len() int }:
		return int64(r.Len()), true
	case *os.File:
		info, err := r.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return 0, false
		}
		offset, err := r.Seek(0, io.SeekCurrent)
		if err != nil || offset > info.Size() {
			return 0, false
		}
		return info.Size() - offset, true
	}
	return 0, false
}

// Download reads a file as it arrives. Close the reader when done. The client's
// timeout applies to a pause in the download, not to all of it.
func (s *SandboxFiles) Download(ctx context.Context, path string) (io.ReadCloser, error) {
	stream, err := s.sandbox.runtimeOpen(ctx, http.MethodGet, pathf("/sandbox/files/download"),
		call{query: filePathQuery{Path: path, RunAs: s.runAs}}, "", s.sandbox.core.transport.Timeout)
	if err != nil {
		return nil, err
	}
	return stream, nil
}

// SandboxFileMakeDirParams are options for SandboxFiles.MakeDir.
type SandboxFileMakeDirParams struct {
	// Parents also makes missing parent directories, which is the default.
	Parents *bool
	// Mode sets the permissions, such as "750".
	Mode string
}

// MakeDir makes a directory and reports whether it is new.
func (s *SandboxFiles) MakeDir(ctx context.Context, path string, params SandboxFileMakeDirParams) (bool, error) {
	type body struct {
		Path    string `json:"path"`
		Parents *bool  `json:"parents,omitzero"`
		Mode    string `json:"mode,omitzero"`
		RunAs   string `json:"runAs,omitzero"`
	}
	type wrapper struct {
		Created bool `json:"created"`
	}
	result, err := fileRequest[wrapper](ctx, s, "mkdir", body{path, params.Parents, params.Mode, s.runAs})
	if err != nil {
		return false, err
	}
	return result.Created, nil
}

type fileEntry struct {
	Entry SandboxFileInfo `json:"entry"`
}

// SandboxFileMoveParams says what to move where.
type SandboxFileMoveParams struct {
	Source      string `json:"from"`
	Destination string `json:"to"`
	// Overwrite replaces what is at Destination.
	Overwrite *bool `json:"overwrite,omitzero"`
}

// Move moves or renames a file or directory.
func (s *SandboxFiles) Move(ctx context.Context, params SandboxFileMoveParams) (*SandboxFileInfo, error) {
	type body struct {
		SandboxFileMoveParams
		RunAs string `json:"runAs,omitzero"`
	}
	result, err := fileRequest[fileEntry](ctx, s, "move", body{params, s.runAs})
	if err != nil {
		return nil, err
	}
	return &result.Entry, nil
}

// SandboxFileCopyParams says what to copy where.
type SandboxFileCopyParams struct {
	Source      string `json:"from"`
	Destination string `json:"to"`
	// Recursive is needed to copy a directory.
	Recursive *bool `json:"recursive,omitzero"`
	// Overwrite replaces what is at Destination.
	Overwrite *bool `json:"overwrite,omitzero"`
}

// Copy copies a file or directory.
func (s *SandboxFiles) Copy(ctx context.Context, params SandboxFileCopyParams) (*SandboxFileInfo, error) {
	type body struct {
		SandboxFileCopyParams
		RunAs string `json:"runAs,omitzero"`
	}
	result, err := fileRequest[fileEntry](ctx, s, "copy", body{params, s.runAs})
	if err != nil {
		return nil, err
	}
	return &result.Entry, nil
}

// SandboxFileDeleteParams are options for SandboxFiles.Delete.
type SandboxFileDeleteParams struct {
	// Recursive is needed to delete a directory that is not empty.
	Recursive *bool
}

// Delete removes a file or directory.
func (s *SandboxFiles) Delete(ctx context.Context, path string, params SandboxFileDeleteParams) error {
	type body struct {
		Path      string `json:"path"`
		Recursive *bool  `json:"recursive,omitzero"`
		RunAs     string `json:"runAs,omitzero"`
	}
	_, err := fileRequest[struct{}](ctx, s, "delete", body{path, params.Recursive, s.runAs})
	return err
}

// SandboxFileChmodParams changes permissions.
type SandboxFileChmodParams struct {
	Path string `json:"path"`
	// Mode is octal, such as "644".
	Mode      string `json:"mode"`
	Recursive *bool  `json:"recursive,omitzero"`
}

// Chmod changes a file's permissions.
func (s *SandboxFiles) Chmod(ctx context.Context, params SandboxFileChmodParams) error {
	type body struct {
		SandboxFileChmodParams
		RunAs string `json:"runAs,omitzero"`
	}
	_, err := fileRequest[struct{}](ctx, s, "chmod", body{params, s.runAs})
	return err
}

// SandboxFileChownParams changes ownership.
type SandboxFileChownParams struct {
	Path      string `json:"path"`
	UID       *int   `json:"uid,omitzero"`
	GID       *int   `json:"gid,omitzero"`
	Recursive *bool  `json:"recursive,omitzero"`
}

// Chown changes a file's owner and group.
func (s *SandboxFiles) Chown(ctx context.Context, params SandboxFileChownParams) error {
	type body struct {
		SandboxFileChownParams
		RunAs string `json:"runAs,omitzero"`
	}
	_, err := fileRequest[struct{}](ctx, s, "chown", body{params, s.runAs})
	return err
}

// SandboxPresignParams are options for a presigned URL.
type SandboxPresignParams struct {
	// ExpiresInSeconds is how long the URL works.
	ExpiresInSeconds *int
	// OneTime makes the URL work once.
	OneTime *bool
}

// SandboxPresignedURL gives access to one file without a token. Anyone with the
// URL can use it.
type SandboxPresignedURL struct {
	response
	Token string `json:"token"`
	Path  string `json:"path"`
	// Method is the HTTP method to use.
	Method    string    `json:"method"`
	ExpiresAt Timestamp `json:"expiresAt"`
	URL       string    `json:"url"`
}

func (s *SandboxFiles) presign(
	ctx context.Context, action, path string, params SandboxPresignParams,
) (*SandboxPresignedURL, error) {
	type body struct {
		Path             string `json:"path"`
		ExpiresInSeconds *int   `json:"expiresInSeconds,omitzero"`
		OneTime          *bool  `json:"oneTime,omitzero"`
		RunAs            string `json:"runAs,omitzero"`
	}
	return fileRequest[SandboxPresignedURL](ctx, s, action, body{path, params.ExpiresInSeconds, params.OneTime, s.runAs})
}

// PresignUpload returns a URL that a file can be uploaded to.
func (s *SandboxFiles) PresignUpload(
	ctx context.Context, path string, params SandboxPresignParams,
) (*SandboxPresignedURL, error) {
	return s.presign(ctx, "presign-upload", path, params)
}

// PresignDownload returns a URL that a file can be downloaded from.
func (s *SandboxFiles) PresignDownload(
	ctx context.Context, path string, params SandboxPresignParams,
) (*SandboxPresignedURL, error) {
	return s.presign(ctx, "presign-download", path, params)
}

// SandboxFileChange is the kind of a SandboxFileWatchEvent.
type SandboxFileChange string

const (
	SandboxFileChangeCreate SandboxFileChange = "create"
	SandboxFileChangeWrite  SandboxFileChange = "write"
	SandboxFileChangeRemove SandboxFileChange = "remove"
	SandboxFileChangeRename SandboxFileChange = "rename"
	SandboxFileChangeChmod  SandboxFileChange = "chmod"
)

// SandboxFileWatchEvent is a change to a file.
type SandboxFileWatchEvent struct {
	Seq  int64  `json:"seq"`
	Path string `json:"path"`
	// Op names what happened, sometimes several things at once, such as
	// "CREATE|WRITE". See Change.
	Op        string    `json:"op"`
	Timestamp Timestamp `json:"timestamp"`
}

// Change returns the main thing that Op names, or "" for an unknown one.
func (e SandboxFileWatchEvent) Change() SandboxFileChange {
	op := strings.ToLower(e.Op)
	switch {
	case strings.Contains(op, "chmod"):
		return SandboxFileChangeChmod
	case strings.Contains(op, "create"):
		return SandboxFileChangeCreate
	case strings.Contains(op, "remove"), strings.Contains(op, "delete"):
		return SandboxFileChangeRemove
	case strings.Contains(op, "rename"):
		return SandboxFileChangeRename
	case strings.Contains(op, "write"):
		return SandboxFileChangeWrite
	}
	return ""
}

// SandboxFileWatchInfo describes a watch.
type SandboxFileWatchInfo struct {
	ID         string     `json:"id"`
	Path       string     `json:"path"`
	Recursive  bool       `json:"recursive"`
	Active     bool       `json:"active"`
	Error      string     `json:"error"`
	CreatedAt  Timestamp  `json:"createdAt"`
	StoppedAt  *Timestamp `json:"stoppedAt"`
	OldestSeq  int64      `json:"oldestSeq"`
	LastSeq    int64      `json:"lastSeq"`
	EventCount int        `json:"eventCount"`
	// Events is set when it was asked for.
	Events []SandboxFileWatchEvent `json:"events"`
}

// SandboxFileWatch records changes to files. Follow them as they happen with
// the package github.com/hyperbrowserai/hyperbrowser-go/sandbox/filewatch, or
// read the recorded ones with SandboxFiles.GetWatch.
type SandboxFileWatch struct {
	// Info is the watch as it was when this value was made.
	Info SandboxFileWatchInfo

	sandbox *Sandbox
}

type watchResponse struct {
	Watch SandboxFileWatchInfo `json:"watch"`
}

// SandboxFileWatchParams are options for SandboxFiles.Watch.
type SandboxFileWatchParams struct {
	// Recursive also watches the directories below.
	Recursive *bool
}

// Watch starts recording changes in a directory. Stop it when done.
func (s *SandboxFiles) Watch(
	ctx context.Context, path string, params SandboxFileWatchParams,
) (*SandboxFileWatch, error) {
	type body struct {
		Path      string `json:"path"`
		Recursive *bool  `json:"recursive,omitzero"`
		RunAs     string `json:"runAs,omitzero"`
	}
	result, err := fileRequest[watchResponse](ctx, s, "watch", body{path, params.Recursive, s.runAs})
	if err != nil {
		return nil, err
	}
	return &SandboxFileWatch{Info: result.Watch, sandbox: s.sandbox}, nil
}

// SandboxFileGetWatchParams are options for SandboxFiles.GetWatch.
type SandboxFileGetWatchParams struct {
	// IncludeEvents also returns the recorded changes.
	IncludeEvents bool
}

// GetWatch returns a watch by its ID.
func (s *SandboxFiles) GetWatch(
	ctx context.Context, id string, params SandboxFileGetWatchParams,
) (*SandboxFileWatch, error) {
	type query struct {
		IncludeEvents bool `query:"includeEvents"`
	}
	result, err := runtimeRequest[watchResponse](ctx, s.sandbox, http.MethodGet, pathf("/sandbox/files/watch/%s", id),
		call{query: query(params)})
	if err != nil {
		return nil, err
	}
	return &SandboxFileWatch{Info: result.Watch, sandbox: s.sandbox}, nil
}

// Stop ends the watch. Stopping one that already ended is not an error.
func (w *SandboxFileWatch) Stop(ctx context.Context) error {
	_, err := w.sandbox.runtimeSend(ctx, http.MethodDelete, pathf("/sandbox/files/watch/%s", w.Info.ID), call{})
	var apiErr *Error
	if errors.As(err, &apiErr) &&
		(apiErr.StatusCode == http.StatusNotFound || apiErr.StatusCode == http.StatusConflict) {
		return nil
	}
	return err
}

// RuntimeWebSocket prepares a connection to the watch's live events. It exists
// for the package sandbox/filewatch; use that instead.
func (w *SandboxFileWatch) RuntimeWebSocket(ctx context.Context, cursor *int64) (*RuntimeWebSocket, error) {
	return w.sandbox.webSocket(ctx, pathf("/sandbox/files/watch/%s/ws", w.Info.ID), cursor)
}

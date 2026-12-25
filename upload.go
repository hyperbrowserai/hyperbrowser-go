package hyperbrowser

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
)

// uploadFile is the file part of a multipart request.
type uploadFile struct {
	reader      io.Reader
	name        string
	contentType string
	owned       io.Closer
}

func (f *uploadFile) close() {
	if f.owned != nil {
		f.owned.Close()
	}
}

// openUpload takes either a local path or a reader with a name.
func openUpload(path string, reader io.Reader, name string) (*uploadFile, error) {
	file := &uploadFile{reader: reader, name: name, contentType: "application/octet-stream"}
	switch {
	case path != "" && reader != nil:
		return nil, invalidRequest("set FilePath or File, not both")
	case path != "":
		opened, err := os.Open(path)
		if err != nil {
			return nil, fileError(path, err)
		}
		info, err := opened.Stat()
		if err == nil && !info.Mode().IsRegular() {
			err = errors.New("not a file")
		}
		if err != nil {
			opened.Close()
			return nil, fileError(path, err)
		}
		file.reader, file.owned = opened, opened
		if file.name == "" {
			file.name = filepath.Base(path)
		}
	case reader == nil:
		return nil, invalidRequest("FilePath or File is required")
	case strings.TrimSpace(name) == "":
		return nil, invalidRequest("FileName is required with File")
	}
	return file, nil
}

func fileError(path string, err error) *Error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	failure := invalidRequest("read %s: %v", path, err)
	failure.Err = err
	return failure
}

// postForm sends a file and text fields as multipart/form-data, reading the
// file as it goes.
func postForm[T any](ctx context.Context, c *core, p path, file *uploadFile, fields [][2]string) (*T, error) {
	reader, writer := io.Pipe()
	form := multipart.NewWriter(writer)
	go func() { writer.CloseWithError(writeForm(form, file, fields)) }()
	// Closing the reader ends the writer if the request ended before it did.
	defer reader.CloseWithError(io.ErrClosedPipe)
	return request[T](ctx, c, http.MethodPost, p, call{
		stream:      reader,
		contentType: form.FormDataContentType(),
		minTimeout:  uploadTimeout,
	})
}

var quoteEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "%0D", "\n", "%0A")

func writeForm(form *multipart.Writer, file *uploadFile, fields [][2]string) error {
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="`+quoteEscaper.Replace(file.name)+`"`)
	header.Set("Content-Type", file.contentType)
	part, err := form.CreatePart(header)
	if err != nil {
		return err
	}
	if _, err := io.Copy(part, file.reader); err != nil {
		if errors.Is(err, io.ErrClosedPipe) {
			return err
		}
		failure := invalidRequest("read %s: %v", file.name, err)
		failure.Err = err
		return failure
	}
	for _, field := range fields {
		if err := form.WriteField(field[0], field[1]); err != nil {
			return err
		}
	}
	return form.Close()
}

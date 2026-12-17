package codeunits

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Files uploaded to a running job (an input field of type "upload"): the browser sends the file
// in pieces small enough for the request size limit, the server keeps it in a temporary file
// that belongs to the job, and the routine reads it with UploadedFile — the field's value is
// the upload's ID. The files are deleted when the job ends.

// DefaultUploadMaxSize is an upload field's size limit when it sets none
const DefaultUploadMaxSize int64 = 20 << 20

// UploadMaxSizeLimit is the largest size an upload field may allow
const UploadMaxSizeLimit int64 = 100 << 20

// UploadPieceMaxSize is the largest piece of a file one request may carry (below the server's
// request size limit)
const UploadPieceMaxSize = 4 << 20

// maxUploadsPerJob: uploads started in one job (a new pick of the file starts a new one)
const maxUploadsPerJob = 20

// The room the uploaded files may take together, counted with their announced sizes: the
// temporary folder of the server's container is in memory
const (
	maxUploadBytesPerJob int64 = 2 * UploadMaxSizeLimit
	maxUploadBytes       int64 = 5 * UploadMaxSizeLimit
)

// uploadBytes: the announced sizes of the uploads of every job
var (
	uploadBytes   int64
	uploadBytesMu sync.Mutex
)

// reserveUploadBytes takes size bytes of the room for uploads; false when they do not fit
func reserveUploadBytes(size int64) bool {
	uploadBytesMu.Lock()
	defer uploadBytesMu.Unlock()
	if uploadBytes+size > maxUploadBytes {
		return false
	}
	uploadBytes += size
	return true
}

// releaseUploadBytes gives them back
func releaseUploadBytes(size int64) {
	uploadBytesMu.Lock()
	uploadBytes -= size
	uploadBytesMu.Unlock()
}

var (
	// ErrUploadNotAllowed: no input request of the job asks for an upload in that field
	ErrUploadNotAllowed = errors.New("no input request of this job takes a file in that field")
	// ErrUploadTooLarge: the file is larger than the field allows
	ErrUploadTooLarge = errors.New("the file is larger than allowed")
	// ErrUploadNotFound: no upload with that ID in the job
	ErrUploadNotFound = errors.New("upload not found")
	// ErrUploadOffset: a piece that does not continue the file where it ends
	ErrUploadOffset = errors.New("the piece does not continue the file")
	// ErrUploadIncomplete: the file has not arrived completely
	ErrUploadIncomplete = errors.New("the file has not been uploaded completely")
	// ErrTooManyUploads: the job has started too many uploads
	ErrTooManyUploads = errors.New("too many uploads in this job")
	// ErrUploadsFull: the uploaded files of the job, or of all jobs, take too much room
	ErrUploadsFull = errors.New("no room for more uploaded files")
)

// Upload is a file uploaded to a running job
type Upload struct {
	ID       string
	Field    string // the input field it was uploaded for
	Name     string // the file's name as the user's computer had it (no path)
	Size     int64  // its size in bytes, as announced when the upload started
	request  string // the input request it was uploaded for
	removed  bool
	received int64
	path     string
	file     *os.File // open while pieces arrive
	mu       sync.Mutex
}

// Received is the number of bytes that have arrived
func (u *Upload) Received() int64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.received
}

// Complete reports whether the whole file has arrived
func (u *Upload) Complete() bool {
	return u.Received() == u.Size
}

// Open reads the uploaded file (complete uploads only); the caller closes it
func (u *Upload) Open() (io.ReadCloser, error) {
	if !u.Complete() {
		return nil, ErrUploadIncomplete
	}
	return os.Open(u.path)
}

// remove deletes the upload's file
func (u *Upload) remove() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.removed {
		return
	}
	u.removed = true
	if u.file != nil {
		u.file.Close()
		u.file = nil
	}
	os.Remove(u.path)
	releaseUploadBytes(u.Size)
}

// UploadFileName is the name of an uploaded file as it is kept: the last element of the path
// the browser sent, without control characters, at most 200 characters; "upload" when nothing
// is left
func UploadFileName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base("/" + name)
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > 200 {
		name = string([]rune(name)[:200])
	}
	if name == "" || name == "/" || name == "." || name == ".." {
		return "upload"
	}
	return name
}

// uploadField is the field of type "upload" named field in one of the job's pending input
// requests, with that request's ID
func (d *Dialog) uploadField(field string) (InputField, string, bool) {
	d.inputMu.Lock()
	defer d.inputMu.Unlock()
	for request, fields := range d.pendingFields {
		for _, f := range fields {
			if f.Name == field && f.Type == "upload" {
				return f, request, true
			}
		}
	}
	return InputField{}, "", false
}

// uploadMaxSize is the size limit of an upload field
func uploadMaxSize(f InputField) int64 {
	if f.MaxSize <= 0 {
		return DefaultUploadMaxSize
	}
	if f.MaxSize > UploadMaxSizeLimit {
		return UploadMaxSizeLimit
	}
	return f.MaxSize
}

// StartUpload begins the upload of a file of size bytes for an upload field one of the job's
// input requests shows; the pieces follow with AppendUpload. Another file picked for the field
// takes the place of the one before.
func (d *Dialog) StartUpload(field, name string, size int64) (*Upload, error) {
	f, request, ok := d.uploadField(field)
	if !ok {
		return nil, ErrUploadNotAllowed
	}
	if size < 0 || size > uploadMaxSize(f) {
		return nil, ErrUploadTooLarge
	}

	d.uploadMu.Lock()
	defer d.uploadMu.Unlock()
	if d.ctx.Err() != nil { // under the lock: removeUploads comes after it
		return nil, ErrUploadNotAllowed
	}
	if d.uploadCount >= maxUploadsPerJob {
		return nil, ErrTooManyUploads
	}
	var jobBytes int64
	for id, previous := range d.uploads {
		if previous.request == request && previous.Field == field {
			delete(d.uploads, id)
			previous.remove()
			continue
		}
		jobBytes += previous.Size
	}
	if jobBytes+size > maxUploadBytesPerJob || !reserveUploadBytes(size) {
		return nil, ErrUploadsFull
	}
	file, err := os.CreateTemp("", "goeasyerp-upload-*")
	if err != nil {
		releaseUploadBytes(size)
		return nil, fmt.Errorf("cannot keep the uploaded file: %w", err)
	}
	upload := &Upload{
		request: request,
		ID:      uuid.New().String(),
		Field:   field,
		Name:    UploadFileName(name),
		Size:    size,
		path:    file.Name(),
		file:    file,
	}
	if size == 0 {
		file.Close()
		upload.file = nil
	}
	if d.uploads == nil {
		d.uploads = make(map[string]*Upload)
		// the files go with the job
		go func() {
			<-d.ctx.Done()
			d.removeUploads()
		}()
	}
	d.uploads[upload.ID] = upload
	d.uploadCount++
	return upload, nil
}

// AppendUpload adds a piece of the file at offset (where the file received so far ends); the
// answer is the number of bytes received
func (d *Dialog) AppendUpload(id string, offset int64, data []byte) (int64, error) {
	upload, ok := d.upload(id)
	if !ok {
		return 0, ErrUploadNotFound
	}
	if len(data) > UploadPieceMaxSize {
		return 0, ErrUploadTooLarge
	}
	upload.mu.Lock()
	defer upload.mu.Unlock()
	if offset != upload.received || upload.file == nil {
		return upload.received, ErrUploadOffset
	}
	if upload.received+int64(len(data)) > upload.Size {
		return upload.received, ErrUploadTooLarge
	}
	_, err := upload.file.Write(data)
	if err != nil {
		return upload.received, fmt.Errorf("cannot keep the uploaded file: %w", err)
	}
	upload.received += int64(len(data))
	if upload.received == upload.Size {
		upload.file.Close()
		upload.file = nil
	}
	return upload.received, nil
}

// upload is the job's upload with the ID
func (d *Dialog) upload(id string) (*Upload, bool) {
	d.uploadMu.Lock()
	defer d.uploadMu.Unlock()
	upload, ok := d.uploads[id]
	return upload, ok
}

// UploadedFile is the complete file uploaded to the job with the ID (an upload field's value)
func (d *Dialog) UploadedFile(id string) (*Upload, error) {
	upload, ok := d.upload(id)
	if !ok {
		return nil, ErrUploadNotFound
	}
	if !upload.Complete() {
		return nil, ErrUploadIncomplete
	}
	return upload, nil
}

// removeUploads deletes the job's uploaded files
func (d *Dialog) removeUploads() {
	d.uploadMu.Lock()
	uploads := d.uploads
	d.uploads = map[string]*Upload{}
	d.uploadMu.Unlock()
	for _, upload := range uploads {
		upload.remove()
	}
}

// UploadedFile is the file the user uploaded in an input field of type "upload" of the running
// job (value: the field's value in the answer of RequestInput); an error without a dialog
func UploadedFile(value string) (*Upload, error) {
	dialog := GetCurrentDialog()
	if dialog == nil {
		return nil, ErrUploadNotFound
	}
	return dialog.UploadedFile(value)
}

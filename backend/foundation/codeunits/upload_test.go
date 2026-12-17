package codeunits

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// An uploaded file keeps the name of the file only: no path, no control characters, not too long
func TestUploadFileName(t *testing.T) {
	for in, want := range map[string]string{
		"prices.csv":               "prices.csv",
		`C:\Users\hans\prices.csv`: "prices.csv",
		"../../etc/passwd":         "passwd",
		"pri\x00ces\n.csv":         "prices.csv",
		"":                         "upload",
		"..":                       "upload",
		"/":                        "upload",
		"  Prisfil Æøå 2026.CSV  ": "Prisfil Æøå 2026.CSV",
		strings.Repeat("a", 300):   strings.Repeat("a", 200),
	} {
		if got := UploadFileName(in); got != want {
			t.Errorf("UploadFileName(%q) = %q, want %q", in, got, want)
		}
	}
}

// Another file picked for a field takes the place of the one before, and the uploaded files of a
// job and of all jobs have a limited room, given back when the jobs end
func TestUploadRoom(t *testing.T) {
	open := func(id string) *Dialog {
		d := OpenDialogWithID("", id)
		t.Cleanup(d.Cancel)
		d.pendingFields = map[string][]InputField{}
		for _, request := range []string{"1", "2", "3"} {
			d.pendingFields[request] = []InputField{{Name: "file" + request, Type: "upload", MaxSize: UploadMaxSizeLimit}}
		}
		return d
	}
	first := open("upload-room-1")
	a, err := first.StartUpload("file1", "a.bin", UploadMaxSizeLimit)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, err := first.StartUpload("file1", "again.bin", UploadMaxSizeLimit); err != nil {
			t.Fatalf("pick %d: %v", i, err)
		}
	}
	if _, err := os.Stat(a.path); !os.IsNotExist(err) || len(first.uploads) != 1 {
		t.Errorf("the file picked before is kept: %v, %d uploads", err, len(first.uploads))
	}
	if _, err := first.AppendUpload(a.ID, 0, []byte("x")); err == nil {
		t.Error("a piece of the file picked before was taken")
	}
	if _, err := first.StartUpload("file2", "b.bin", UploadMaxSizeLimit); err != nil {
		t.Fatal(err)
	}
	if _, err := first.StartUpload("file3", "c.bin", 1); !errors.Is(err, ErrUploadsFull) {
		t.Errorf("past the job's room: %v", err)
	}

	// the other jobs fill the server's room
	second, third := open("upload-room-2"), open("upload-room-3")
	for _, d := range []*Dialog{second, third} {
		for _, field := range []string{"file1", "file2"} {
			_, err = d.StartUpload(field, "d.bin", UploadMaxSizeLimit)
		}
	}
	if !errors.Is(err, ErrUploadsFull) {
		t.Errorf("past the server's room: %v", err)
	}
	for _, d := range []*Dialog{first, second, third} {
		d.Cancel()
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		uploadBytesMu.Lock()
		left := uploadBytes
		uploadBytesMu.Unlock()
		if left == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d bytes are still taken after the jobs ended", left)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

package themes

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// riff makes a WebP file of the given chunks
func riff(chunks ...[]byte) []byte {
	body := []byte("WEBP")
	for _, c := range chunks {
		body = append(body, c...)
	}
	out := append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...)
	return append(out, body...)
}

func chunk(fourcc string, data []byte) []byte {
	out := append([]byte(fourcc), binary.LittleEndian.AppendUint32(nil, uint32(len(data)))...)
	out = append(out, data...)
	if len(data)%2 == 1 {
		out = append(out, 0)
	}
	return out
}

// vp8lHeader: a lossless frame header of w×h (the image data left out)
func vp8lHeader(w, h int) []byte {
	bits := uint32(w-1) | uint32(h-1)<<14
	return append([]byte{0x2f}, binary.LittleEndian.AppendUint32(nil, bits)...)
}

func vp8x(w, h int) []byte {
	d := make([]byte, 10)
	d[4], d[5], d[6] = byte(w-1), byte((w-1)>>8), byte((w-1)>>16)
	d[7], d[8], d[9] = byte(h-1), byte((h-1)>>8), byte((h-1)>>16)
	return d
}

// A WebP whose frame is larger than its canvas, or larger than the limits, is refused before
// anything is decoded
func TestWebPFrameIsChecked(t *testing.T) {
	for name, data := range map[string][]byte{
		"canvas 1x1, frame 16000x16000": riff(chunk("VP8X", vp8x(1, 1)), chunk("VP8L", vp8lHeader(16000, 16000))),
		"frame 16000x16000":             riff(chunk("VP8L", vp8lHeader(16000, 16000))),
		"two frames":                    riff(chunk("VP8L", vp8lHeader(10, 10)), chunk("VP8L", vp8lHeader(10, 10))),
		"animation":                     riff(chunk("VP8X", vp8x(10, 10)), chunk("ANIM", make([]byte, 6)), chunk("VP8L", vp8lHeader(10, 10))),
	} {
		start := time.Now()
		if _, err := ProcessImage(data, WallpaperWidth); !errors.Is(err, ErrImage) {
			t.Errorf("%s: %v", name, err)
		}
		if time.Since(start) > time.Second {
			t.Errorf("%s took %v", name, time.Since(start))
		}
	}
	if w, h, ok := webpFrame(riff(chunk("VP8X", vp8x(300, 200)), chunk("VP8L", vp8lHeader(300, 200)))); !ok || w != 300 || h != 200 {
		t.Errorf("canvas and frame 300x200: %d %d %v", w, h, ok)
	}
}

// The WebP files of the decoder's own tests (lossy, lossless, with alpha) are still accepted
func TestWebPFilesAccepted(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "golang.org/x/image").Output()
	if err != nil {
		t.Skipf("the image module's files: %v", err)
	}
	files, _ := filepath.Glob(filepath.Join(strings.TrimSpace(string(out)), "testdata", "*.webp"))
	if len(files) == 0 {
		t.Skip("no WebP files")
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ProcessImage(raw, WallpaperWidth); err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
		}
	}
}

// jpegWithScans: a baseline JPEG whose scan is repeated n times
func jpegWithScans(t *testing.T, n int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 16, 16)), nil); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	sos := bytes.Index(raw, []byte{0xff, 0xda})
	scan := raw[sos : len(raw)-2] // up to the end-of-image marker
	out := append([]byte(nil), raw[:sos]...)
	for range n {
		out = append(out, scan...)
	}
	return append(out, 0xff, 0xd9)
}

// A JPEG with more scans than any real one is refused before it is decoded
func TestJPEGScansAreCounted(t *testing.T) {
	if n := jpegScans(jpegWithScans(t, 1)); n != 1 {
		t.Errorf("one scan counted as %d", n)
	}
	if n := jpegScans(jpegWithScans(t, 150)); n != 150 {
		t.Errorf("150 scans counted as %d", n)
	}
	if _, err := ProcessImage(jpegWithScans(t, 1), WallpaperWidth); err != nil {
		t.Errorf("one scan: %v", err)
	}
	if _, err := ProcessImage(jpegWithScans(t, maxJPEGScans+1), WallpaperWidth); !errors.Is(err, ErrImage) {
		t.Errorf("%d scans: %v", maxJPEGScans+1, err)
	}
}

// One image is decoded at a time; the next waits, then gives up with ErrImageBusy
func TestImagesOneAtATime(t *testing.T) {
	old := imageWait
	imageWait = 100 * time.Millisecond
	t.Cleanup(func() { imageWait = old })
	release, err := takeImageSlot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ProcessImage(jpegWithScans(t, 1), WallpaperWidth); !errors.Is(err, ErrImageBusy) {
		t.Errorf("while another image is processed: %v", err)
	}
	release()
	if _, err := ProcessImage(jpegWithScans(t, 1), WallpaperWidth); err != nil {
		t.Errorf("after: %v", err)
	}
}

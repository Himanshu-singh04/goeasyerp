package themes

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers the WebP decoder
)

// Image limits: a theme image is decoded, so its size is checked first (decompression bomb)
const (
	MaxImageSide   = 8000
	MaxImagePixels = 20_000_000
	WallpaperWidth = 2560
	PreviewWidth   = 1600
	ThumbWidth     = 480
)

// ErrImage is returned for a file that is not an acceptable image.
var ErrImage = errors.New("not a PNG, JPEG or WebP image of acceptable size")

// ErrImageBusy: other images were being processed for longer than imageWait
var ErrImageBusy = errors.New("images are being processed, try again in a moment")

// Decoding and scaling an image of the largest size takes several hundred MB for a moment: one
// image at a time on the server, others wait up to imageWait
var imageSlot = make(chan struct{}, 1)

var imageWait = 30 * time.Second // a variable for the tests

// maxJPEGScans: a progressive JPEG has about ten scans; each scan is a pass over the whole image
const maxJPEGScans = 100

// takeImageSlot waits for the image slot; the returned function gives it back
func takeImageSlot() (func(), error) {
	timer := time.NewTimer(imageWait)
	defer timer.Stop()
	select {
	case imageSlot <- struct{}{}:
		return func() { <-imageSlot }, nil
	case <-timer.C:
		return nil, ErrImageBusy
	}
}

// Image is a theme image as stored: always re-encoded by us, never the downloaded bytes.
type Image struct {
	ContentType   string
	Data          []byte
	Width, Height int
	SHA256        string
}

// ProcessImage checks a downloaded image and re-encodes it (JPEG, or PNG when it has
// transparency), scaled down to maxWidth. Re-encoding drops whatever else the file carried
// (metadata such as GPS positions, a script or HTML appended to the image), so only pixels
// reach the browser. Only PNG, JPEG and WebP are accepted — never SVG (it can hold scripts)
// or GIF.
func ProcessImage(raw []byte, maxWidth int) (Image, error) {
	if !sniffImage(raw) {
		return Image{}, ErrImage
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "png" && format != "jpeg" && format != "webp") {
		return Image{}, ErrImage
	}
	if !sizeAllowed(cfg.Width, cfg.Height) {
		return Image{}, fmt.Errorf("%w (%dx%d)", ErrImage, cfg.Width, cfg.Height)
	}
	// what the decoder allocates and works through is decided by the file's own frame and
	// scans, not only by the size its header names
	switch format {
	case "webp":
		w, h, ok := webpFrame(raw)
		if !ok || w != cfg.Width || h != cfg.Height {
			return Image{}, ErrImage
		}
	case "jpeg":
		if jpegScans(raw) > maxJPEGScans {
			return Image{}, ErrImage
		}
	}
	release, err := takeImageSlot()
	if err != nil {
		return Image{}, err
	}
	defer release()
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil || src.Bounds().Dx() != cfg.Width || src.Bounds().Dy() != cfg.Height {
		return Image{}, ErrImage
	}
	return encode(src, maxWidth)
}

// sizeAllowed: the sides and pixels of an image that may be decoded
func sizeAllowed(w, h int) bool {
	return w > 0 && h > 0 && w <= MaxImageSide && h <= MaxImageSide && w*h <= MaxImagePixels
}

// webpFrame returns the size of a WebP's one image frame (VP8 or VP8L), read from its chunks;
// false for an animation, more than one frame, or a frame whose size differs from the canvas of
// an extended file (VP8X)
func webpFrame(raw []byte) (int, int, bool) {
	canvasW, canvasH, frameW, frameH, frames := 0, 0, 0, 0, 0
	for pos := 12; pos+8 <= len(raw); {
		fourcc := string(raw[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(raw[pos+4 : pos+8]))
		start := pos + 8
		if size < 0 || size > len(raw)-start {
			return 0, 0, false
		}
		data := raw[start : start+size]
		switch fourcc {
		case "VP8X":
			if len(data) < 10 {
				return 0, 0, false
			}
			canvasW = 1 + (int(data[4]) | int(data[5])<<8 | int(data[6])<<16)
			canvasH = 1 + (int(data[7]) | int(data[8])<<8 | int(data[9])<<16)
		case "ANIM", "ANMF":
			return 0, 0, false
		case "VP8 ":
			if len(data) < 10 || data[3] != 0x9d || data[4] != 0x01 || data[5] != 0x2a {
				return 0, 0, false
			}
			frameW = int(binary.LittleEndian.Uint16(data[6:8]) & 0x3fff)
			frameH = int(binary.LittleEndian.Uint16(data[8:10]) & 0x3fff)
			frames++
		case "VP8L":
			if len(data) < 5 || data[0] != 0x2f {
				return 0, 0, false
			}
			bits := binary.LittleEndian.Uint32(data[1:5])
			frameW = 1 + int(bits&0x3fff)
			frameH = 1 + int((bits>>14)&0x3fff)
			frames++
		}
		pos = start + size + size&1
	}
	if frames != 1 || !sizeAllowed(frameW, frameH) {
		return 0, 0, false
	}
	if canvasW != 0 && (canvasW != frameW || canvasH != frameH) {
		return 0, 0, false
	}
	return frameW, frameH, true
}

// jpegScans counts the scans (SOS markers) of a JPEG, walking its segments: a marker inside
// the compressed data is always followed by 0x00 or a restart number
func jpegScans(raw []byte) int {
	scans := 0
	for i := 2; i+3 < len(raw); {
		if raw[i] != 0xff {
			return scans // not a marker: the decoder refuses the file
		}
		marker := raw[i+1]
		i += 2
		switch {
		case marker == 0xff:
			i-- // a fill byte
			continue
		case marker == 0xd9: // end of image
			return scans
		case marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7):
			continue // no length
		}
		i += int(raw[i])<<8 | int(raw[i+1])
		if marker != 0xda {
			continue
		}
		scans++
		// the scan's compressed data, up to the next marker
		for i+1 < len(raw) && (raw[i] != 0xff || raw[i+1] == 0x00 || (raw[i+1] >= 0xd0 && raw[i+1] <= 0xd7)) {
			i++
		}
	}
	return scans
}

// Thumbnail makes a small JPEG/PNG of an image already processed by ProcessImage.
func Thumbnail(img Image) (Image, error) {
	release, err := takeImageSlot()
	if err != nil {
		return Image{}, err
	}
	defer release()
	src, _, err := image.Decode(bytes.NewReader(img.Data))
	if err != nil {
		return Image{}, ErrImage
	}
	return encode(src, ThumbWidth)
}

func encode(src image.Image, maxWidth int) (Image, error) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > maxWidth {
		h = max(h*maxWidth/w, 1)
		w = maxWidth
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
		src = dst
	}
	var buf bytes.Buffer
	out := Image{Width: w, Height: h}
	if o, ok := src.(interface{ Opaque() bool }); ok && !o.Opaque() {
		if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, src); err != nil {
			return Image{}, err
		}
		out.ContentType = "image/png"
	} else {
		if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: 85}); err != nil {
			return Image{}, err
		}
		out.ContentType = "image/jpeg"
	}
	out.Data = buf.Bytes()
	sum := sha256.Sum256(out.Data)
	out.SHA256 = hex.EncodeToString(sum[:])
	return out, nil
}

// sniffImage checks the magic bytes of PNG, JPEG and WebP.
func sniffImage(b []byte) bool {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return true
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		return true
	case len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return true
	}
	return false
}

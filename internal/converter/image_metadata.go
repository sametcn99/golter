package converter

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"io"
	"os"
)

// Keep only display orientation and the colour profile. Other EXIF fields
// (notably GPS) must not be copied to the converted image.
type imageMetadata struct {
	orientation    int
	profile        []byte
	losslessOffset int64
	losslessSize   uint32
}

const maxImageMetadata = 8 << 20

func (m *imageMetadata) exif(b []byte) error {
	b = bytes.TrimPrefix(b, []byte("Exif\x00\x00"))
	invalid := errors.New("invalid EXIF orientation directory")
	if len(b) < 8 {
		return invalid
	}
	var order binary.ByteOrder
	switch string(b[:4]) {
	case "II*\x00":
		order = binary.LittleEndian
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return invalid
	}
	off := int64(order.Uint32(b[4:]))
	if off == 0 {
		return nil
	}
	if off < 8 || off+2 > int64(len(b)) {
		return invalid
	}
	table := b[off:]
	n := int(order.Uint16(table))
	if n > (len(table)-2)/12 {
		return invalid
	}
	for i := 0; i < n; i++ {
		entry := table[2+i*12:]
		if order.Uint16(entry) != 0x112 {
			continue
		}
		v := int(order.Uint16(entry[8:]))
		if order.Uint16(entry[2:]) != 3 || order.Uint32(entry[4:]) != 1 || v < 1 || v > 8 || m.orientation != 0 && m.orientation != v {
			return invalid
		}
		m.orientation = v
	}
	return nil
}

func inspectImage(ctx context.Context, f *os.File, format string) (imageMetadata, error) {
	var m imageMetadata
	var err error
	switch format {
	case "jpeg":
		err = m.jpeg(ctx, f)
	case "png", "webp":
		err = m.chunks(ctx, f, format)
	}
	if err != nil {
		return m, err
	}
	if p := m.profile; p != nil {
		if len(p) < 128 || int(binary.BigEndian.Uint32(p)) != len(p) || string(p[36:40]) != "acsp" {
			return m, errors.New("invalid ICC profile")
		}
		if string(p[16:20]) != "RGB " {
			return m, errors.New("non-RGB ICC profile requires colour conversion")
		}
	}
	return m, nil
}

func (m *imageMetadata) jpeg(ctx context.Context, f *os.File) error {
	r := contextReader{ctx, io.NewSectionReader(f, 2, maxImageMetadata)}
	var parts [256][]byte
	total := 0
	for {
		var header [4]byte
		if _, err := io.ReadFull(r, header[:2]); err != nil {
			return err
		}
		if header[0] != 0xff {
			return errors.New("invalid JPEG marker")
		}
		for header[1] == 0xff {
			if _, err := io.ReadFull(r, header[1:2]); err != nil {
				return err
			}
		}
		marker := header[1]
		if marker == 0xda || marker == 0xd9 {
			break
		}
		if marker == 1 || marker >= 0xd0 && marker <= 0xd7 {
			continue
		}
		if _, err := io.ReadFull(r, header[2:]); err != nil {
			return err
		}
		n := int(binary.BigEndian.Uint16(header[2:])) - 2
		if n < 0 {
			return errors.New("invalid JPEG segment length")
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return err
		}
		if marker == 0xe1 && bytes.HasPrefix(b, []byte("Exif\x00\x00")) {
			if err := m.exif(b); err != nil {
				return err
			}
		}
		if marker == 0xe2 && bytes.HasPrefix(b, []byte("ICC_PROFILE\x00")) {
			if n <= 14 || b[12] == 0 || b[12] > b[13] || parts[b[12]] != nil || total != 0 && int(b[13]) != total {
				return errors.New("invalid JPEG ICC sequence")
			}
			total = int(b[13])
			parts[b[12]] = b[14:]
		}
	}
	for i := 1; i <= total; i++ {
		if parts[i] == nil {
			return errors.New("missing JPEG ICC segment")
		}
		m.profile = append(m.profile, parts[i]...)
	}
	return nil
}

// Walk chunk headers with ReadAt so pixel data is never buffered here.
func (m *imageMetadata) chunks(ctx context.Context, f *os.File, format string) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	pos := int64(8)
	if format == "webp" {
		pos = 12
	}
	budget := int64(maxImageMetadata)
	for count := 0; pos < info.Size(); count++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if count >= 1<<17 {
			return errors.New("too many image chunks")
		}
		var hdr [8]byte
		if _, err := f.ReadAt(hdr[:], pos); err != nil {
			return err
		}
		kind := string(hdr[4:])
		n := int64(binary.BigEndian.Uint32(hdr[:]))
		start := pos + 8
		pos = start + n + 4
		if format == "webp" {
			kind = string(hdr[:4])
			n = int64(binary.LittleEndian.Uint32(hdr[4:]))
			pos = start + n + (n & 1)
		}
		if pos > info.Size() {
			return io.ErrUnexpectedEOF
		}
		if format == "png" {
			if kind == "IEND" {
				break
			}
			if kind == "acTL" {
				return errors.New("animated PNG cannot be exported as a still image")
			}
			if kind != "eXIf" && kind != "iCCP" {
				continue
			}
		} else {
			if kind == "ANIM" || kind == "ANMF" {
				return errors.New("animated WebP cannot be exported as a still image")
			}
			if kind == "VP8L" {
				m.losslessOffset = start - 8
				m.losslessSize = uint32(n)
			}
			if kind != "EXIF" && kind != "ICCP" {
				continue
			}
		}
		budget -= n
		if budget < 0 || n == 0 {
			return errors.New("invalid or oversized image metadata")
		}
		b := make([]byte, n)
		if _, err := f.ReadAt(b, start); err != nil {
			return err
		}
		switch kind {
		case "EXIF", "eXIf":
			if err := m.exif(b); err != nil {
				return err
			}
		case "ICCP", "iCCP":
			if m.profile != nil {
				return errors.New("duplicate ICC profile")
			}
			if kind == "ICCP" {
				m.profile = b
				continue
			}
			sep := bytes.IndexByte(b, 0)
			if sep < 1 || sep > 79 || sep+2 >= len(b) || b[sep+1] != 0 {
				return errors.New("invalid PNG iCCP header")
			}
			zr, err := zlib.NewReader(bytes.NewReader(b[sep+2:]))
			if err != nil {
				return err
			}
			m.profile, err = io.ReadAll(io.LimitReader(zr, maxImageMetadata+1))
			err = errors.Join(err, zr.Close())
			if err != nil {
				return err
			}
			if len(m.profile) > maxImageMetadata {
				return errors.New("ICC profile exceeds limit")
			}
		}
	}
	return nil
}

// A lossless VP8X file may advertise alpha in its extended header even
// though VP8L carries alpha internally. Give x/image the VP8L stream alone.
func (m imageMetadata) losslessReader(f *os.File) io.Reader {
	var hdr [12]byte
	copy(hdr[:], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:], 12+m.losslessSize+(m.losslessSize&1))
	copy(hdr[8:], "WEBP")
	return io.MultiReader(bytes.NewReader(hdr[:]), io.NewSectionReader(f, m.losslessOffset, 8+int64(m.losslessSize)+int64(m.losslessSize&1)))
}

type orientedImage struct {
	image.Image
	orientation int
}

func (o orientedImage) Bounds() image.Rectangle {
	r := o.Image.Bounds()
	if o.orientation >= 5 {
		return image.Rect(0, 0, r.Dy(), r.Dx())
	}
	return image.Rect(0, 0, r.Dx(), r.Dy())
}
func (o orientedImage) At(x, y int) color.Color {
	r := o.Image.Bounds()
	if o.orientation >= 5 {
		x, y = y, x
	}
	switch o.orientation {
	case 2, 3, 7, 8:
		x = r.Dx() - 1 - x
	}
	switch o.orientation {
	case 3, 4, 6, 7:
		y = r.Dy() - 1 - y
	}
	return o.Image.At(x+r.Min.X, y+r.Min.Y)
}

// Insert an ancillary chunk after the fixed header without buffering pixels.
type profileWriter struct {
	dst       io.Writer
	remaining int
	chunk     []byte
}

func (w *profileWriter) Write(p []byte) (int, error) {
	sent := 0
	if w.remaining > 0 {
		n, err := w.dst.Write(p[:min(w.remaining, len(p))])
		w.remaining -= n
		if err != nil || w.remaining > 0 {
			return n, err
		}
		sent = n
		if _, err := w.dst.Write(w.chunk); err != nil {
			return n, err
		}
	}
	n, err := w.dst.Write(p[sent:])
	return n + sent, err
}

func (m imageMetadata) writer(w io.Writer, ext string) (io.Writer, error) {
	if m.profile == nil {
		return w, nil
	}
	var buf bytes.Buffer
	if ext == ".png" {
		buf.WriteString("\x00\x00\x00\x00iCCPICC\x00\x00")
		z := zlib.NewWriter(&buf)
		if _, err := z.Write(m.profile); err != nil {
			return nil, err
		}
		if err := z.Close(); err != nil {
			return nil, err
		}
		binary.BigEndian.PutUint32(buf.Bytes(), uint32(buf.Len()-8))
		buf.Write(binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(buf.Bytes()[4:])))
		return &profileWriter{w, 33, buf.Bytes()}, nil
	}
	if ext == ".jpg" || ext == ".jpeg" {
		const block = 65535 - 16
		total := (len(m.profile) + block - 1) / block
		for i := 0; i < total; i++ {
			part := m.profile[i*block : min((i+1)*block, len(m.profile))]
			buf.Write([]byte{0xff, 0xe2})
			buf.Write(binary.BigEndian.AppendUint16(nil, uint16(16+len(part))))
			buf.WriteString("ICC_PROFILE\x00")
			buf.Write([]byte{byte(i + 1), byte(total)})
			buf.Write(part)
		}
		return &profileWriter{w, 2, buf.Bytes()}, nil
	}
	return nil, fmt.Errorf("cannot embed ICC in %s", ext)
}

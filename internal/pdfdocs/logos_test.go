package pdfdocs

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"testing"
)

func pngClaimingSize(width, height uint32) []byte {
	var header bytes.Buffer
	_ = binary.Write(&header, binary.BigEndian, width)
	_ = binary.Write(&header, binary.BigEndian, height)
	header.Write([]byte{8, 2, 0, 0, 0})
	var out bytes.Buffer
	out.WriteString("\x89PNG\r\n\x1a\n")
	_ = binary.Write(&out, binary.BigEndian, uint32(header.Len()))
	chunk := append([]byte("IHDR"), header.Bytes()...)
	out.Write(chunk)
	_ = binary.Write(&out, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return out.Bytes()
}

func TestJPEGOnWhiteRefusesALogoWhoseHeaderClaimsAHugeImage(t *testing.T) {
	if printed := jpegOnWhite(pngClaimingSize(30000, 30000)); printed != nil {
		t.Fatalf("printed %d bytes for an oversized logo", len(printed))
	}
}

func TestJPEGOnWhitePrintsAStoredSizedLogo(t *testing.T) {
	var stored bytes.Buffer
	if err := png.Encode(&stored, image.NewRGBA(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatalf("encode logo: %v", err)
	}
	if printed := jpegOnWhite(stored.Bytes()); len(printed) == 0 {
		t.Fatal("a 64px logo was not printed")
	}
}

func TestJPEGOnWhiteRefusesADecodableLogoOverThePixelCap(t *testing.T) {
	var stored bytes.Buffer
	if err := png.Encode(&stored, image.NewGray(image.Rect(0, 0, maxLogoPixels+1, 8))); err != nil {
		t.Fatalf("encode logo: %v", err)
	}
	if printed := jpegOnWhite(stored.Bytes()); printed != nil {
		t.Fatalf("printed %d bytes for a logo wider than %d pixels", len(printed), maxLogoPixels)
	}
}

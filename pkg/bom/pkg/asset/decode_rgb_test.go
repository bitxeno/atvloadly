package asset

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestDecodeImageRejectsMissingPixels(t *testing.T) {
	if _, err := decodeImage("ARGB", 2, 2, bytes.NewReader(make([]byte, 15))); err == nil {
		t.Fatal("want an error for a short pixel buffer")
	}
	if _, err := decodeImage("GA8", 2, 2, bytes.NewReader(make([]byte, 7))); err == nil {
		t.Fatal("want an error for a short pixel buffer")
	}
}

func TestDecodeImageRejectsZeroSize(t *testing.T) {
	var data bytes.Buffer
	for _, v := range []any{[4]byte{}, uint32(0), kRenditionCompressionType_uncompressed, uint32(4), [4]byte{}} {
		if err := binary.Write(&data, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := (&asset{}).decodeImage("ARGB", &data, &csiheader{Width: 2}); err == nil {
		t.Fatal("want an error for an image without height")
	}
}

package asset

import (
	"bytes"
	"encoding/binary"
	"image"
	"os"
	"runtime"
	"testing"

	lzfse "github.com/bitxeno/lzfse-go"
)

const testWidth, testHeight = 64, 64

type testBand struct {
	height uint32
	data   []byte
}

func testPixels(rows int) []byte {
	pixels := make([]byte, testWidth*rows*4)
	for i := range pixels {
		pixels[i] = byte(i / 7)
	}
	return pixels
}

func compress(t *testing.T, data []byte) []byte {
	t.Helper()
	compressed, err := lzfse.EncodeBuffer(data)
	if err != nil {
		t.Fatal(err)
	}
	return compressed
}

// compressChunks compresses the parts one by one, each after its length.
func compressChunks(t *testing.T, order binary.AppendByteOrder, parts ...[]byte) []byte {
	t.Helper()
	var data []byte
	for _, part := range parts {
		chunk := compress(t, part)
		data = append(order.AppendUint32(data, uint32(len(chunk))), chunk...)
	}
	return data
}

// bandedImage builds a version 3 rendition.
func bandedImage(compression RenditionCompressionType, bands ...testBand) []byte {
	data := []byte("MLEC")
	for _, v := range []uint32{3, uint32(compression), uint32(len(bands))} {
		data = binary.LittleEndian.AppendUint32(data, v)
	}
	for _, band := range bands {
		data = append(data, "KCBC"...)
		for _, v := range []uint32{0, 0, band.height, uint32(len(band.data))} {
			data = binary.LittleEndian.AppendUint32(data, v)
		}
		data = append(data, band.data...)
	}
	return data
}

func decodeTestImage(data []byte) (image.Image, error) {
	header := &csiheader{Width: testWidth, Height: testHeight}
	return (&asset{}).decodeImage("ARGB", bytes.NewReader(data), header)
}

func TestDecodeImageReadsLZFSE(t *testing.T) {
	pixels := testPixels(testHeight)
	half := len(pixels) / 2
	plain := compress(t, pixels)
	whole := func(data []byte) []testBand { return []testBand{{height: testHeight, data: data}} }

	for name, bands := range map[string][]testBand{
		"plain":                 whole(plain),
		"after a prefix":        whole(append(make([]byte, 12), plain...)),
		"band without a height": {{data: plain}},
		"chunks":                whole(compressChunks(t, binary.LittleEndian, pixels[:5000], pixels[5000:])),
		"big-endian chunks":     whole(compressChunks(t, binary.BigEndian, pixels[:5000], pixels[5000:])),
		"two bands": {
			{height: testHeight / 2, data: compress(t, pixels[:half])},
			{height: testHeight / 2, data: compress(t, pixels[half:])},
		},
		"uneven bands": {
			{height: testHeight / 2, data: compress(t, pixels[:half+testWidth*4])},
			{height: testHeight / 2, data: compress(t, pixels[half+testWidth*4:])},
		},
	} {
		img, err := decodeTestImage(bandedImage(kRenditionCompressionType_lzfse, bands...))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := img.(*BGRA).Pix; !bytes.Equal(got, pixels) {
			t.Errorf("%s: the pixels differ", name)
		}
	}
}

func TestDecodeLZFSEChunked(t *testing.T) {
	pixels := testPixels(testHeight)
	data := compressChunks(t, binary.BigEndian, pixels[:5000], pixels[5000:])

	got, ok := decodeLZFSEChunked(data, make([]byte, len(pixels)+1), binary.BigEndian)
	if !ok || !bytes.Equal(got, pixels) {
		t.Fatal("the chunks were not joined")
	}
	if _, ok := decodeLZFSEChunked(data, make([]byte, len(pixels)-1), binary.BigEndian); ok {
		t.Fatal("decoded more than fits")
	}
}

// A broken file must not make the decoder ask for much more memory than the
// image needs.
func TestDecodeImageLimitsMemory(t *testing.T) {
	garbage := bytes.Repeat([]byte{0, 0, 0, 8, 1, 2, 3, 4, 5, 6, 7, 8}, 40)
	broken := append([]byte("bvx2"), garbage...)
	many := make([]testBand, 20000)
	for i := range many {
		many[i].data = garbage[:12]
	}
	lzfseImage := func(bands ...testBand) []byte {
		return bandedImage(kRenditionCompressionType_lzfse, bands...)
	}

	for name, data := range map[string][]byte{
		"tall band":            lzfseImage(testBand{height: 1 << 24, data: garbage}),
		"tallest band":         lzfseImage(testBand{height: 1<<32 - 1, data: garbage}),
		"bands without height": lzfseImage(many...),
		"broken stream":        lzfseImage(testBand{height: testHeight, data: broken}),
		"broken chunks":        lzfseImage(testBand{height: testHeight, data: garbage}),
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := decodeTestImage(data)
		runtime.ReadMemStats(&after)

		if err == nil {
			t.Errorf("%s: decoded", name)
		}
		if used := after.TotalAlloc - before.TotalAlloc; used > maxDecodedBytes {
			t.Errorf("%s: allocated %d MB", name, used>>20)
		}
	}
}

func FuzzImageCandidates(f *testing.F) {
	data, err := os.ReadFile("../bom/test_data/Assets.car")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(data)
	f.Fuzz(func(_ *testing.T, data []byte) {
		if a, err := NewWithReadSeeker(bytes.NewReader(data)); err == nil {
			_, _ = a.ImageCandidates("AppIcon")
		}
	})
}

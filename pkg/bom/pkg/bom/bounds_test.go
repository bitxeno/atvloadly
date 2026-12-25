package bom

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"runtime"
	"testing"
)

func TestCountsLargerThanFile(t *testing.T) {
	original, err := os.ReadFile("test_data/Assets.car")
	if err != nil {
		t.Fatal(err)
	}
	header := Header{}
	if err := binary.Read(bytes.NewReader(original), binary.BigEndian, &header); err != nil {
		t.Fatal(err)
	}
	for name, offset := range map[string]uint32{"block table": header.IndexOffset, "vars": header.VarsOffset} {
		t.Run(name, func(t *testing.T) {
			data := bytes.Clone(original)
			binary.BigEndian.PutUint32(data[offset:], 1<<24)

			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			err := New(bytes.NewReader(data)).Parse()
			runtime.ReadMemStats(&after)
			if err == nil {
				t.Fatal("want an error")
			}
			if used := after.TotalAlloc - before.TotalAlloc; used > 32<<20 {
				t.Fatalf("parsing a %d byte file allocated %d bytes", len(data), used)
			}
		})
	}
}

func TestTreeLoop(t *testing.T) {
	// A tree entry followed by its only node, an empty leaf that names itself
	// as the next leaf.
	var data bytes.Buffer
	for _, v := range []any{TreeEntry{Index: 2}, uint16(1), uint16(0), uint32(2), uint32(0)} {
		if err := binary.Write(&data, binary.BigEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	entrySize := uint32(binary.Size(TreeEntry{}))
	b := &bom{
		r:    bytes.NewReader(data.Bytes()),
		vars: []Var{{Name: "TREE", Index: 1}},
		blockTable: &BlockTable{BlockPointers: []*Pointer{
			{}, {Address: 0, Length: entrySize}, {Address: entrySize, Length: 12},
		}},
	}
	err := b.ReadTree("TREE", func(k, d io.Reader) error { return nil })
	if !errors.Is(err, ErrTreeLoop) {
		t.Fatalf("ReadTree = %v, want %v", err, ErrTreeLoop)
	}
}

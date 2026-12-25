package reader

import (
	"bytes"
	"io"
	"testing"
)

func TestReadPastEndOfFile(t *testing.T) {
	r := New(bytes.NewReader([]byte("abcd")), 2, 8)
	buf := make([]byte, 8)
	if n, err := r.Read(buf); n != 2 || err != nil {
		t.Fatalf("first Read = %d, %v; want 2, nil", n, err)
	}
	if n, err := r.Read(buf); n != 0 || err != io.EOF {
		t.Fatalf("second Read = %d, %v; want 0, EOF", n, err)
	}
}

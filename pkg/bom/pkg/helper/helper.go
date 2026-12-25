package helper

import (
	"bytes"
	"io"
)

func ReadString(r io.Reader, len int) (string, error) {
	buf, err := ReadBytes(r, int64(len))
	return string(buf), err
}

// ReadBytes reads exactly n bytes. The buffer grows with the data read, so a
// length taken from a broken file cannot allocate more than the file holds.
func ReadBytes(r io.Reader, n int64) ([]byte, error) {
	var buf bytes.Buffer
	if _, err := io.CopyN(&buf, r, n); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return buf.Bytes(), nil
}

func MustReadString(r io.Reader, len int) string {
	s, err := ReadString(r, len)
	if err != nil {
		panic(err)
	}
	return s
}

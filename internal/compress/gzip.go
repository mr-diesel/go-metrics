package compress

import (
	"bytes"
	"compress/gzip"
	"io"
)

func Compress(data []byte) ([]byte, error) {
	var b bytes.Buffer
	gzipWriter := NewCompressWriter(&b)

	_, err := gzipWriter.Write(data)
	if err != nil {
		return nil, err
	}

	err = gzipWriter.Close()

	if err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func NewDecompressReader(r io.Reader) (io.ReadCloser, error) {
	return gzip.NewReader(r)
}

func NewCompressWriter(w io.Writer) io.WriteCloser {
	return gzip.NewWriter(w)
}

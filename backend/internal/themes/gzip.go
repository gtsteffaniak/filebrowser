package themes

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"

	themecss "github.com/gtsteffaniak/filebrowser/backend/internal/themes/css"
)

func GzipSource(src []byte) ([]byte, error) {
	if len(src) == 0 {
		return nil, fmt.Errorf("empty source")
	}
	if len(src) > themecss.MaxSourceBytes {
		return nil, fmt.Errorf("source exceeds %d bytes", themecss.MaxSourceBytes)
	}
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, 6)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(src); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	out := buf.Bytes()
	if len(out) > themecss.MaxCompressedBytes {
		return nil, fmt.Errorf("compressed source exceeds %d bytes", themecss.MaxCompressedBytes)
	}
	return out, nil
}

func GunzipSource(blob []byte) ([]byte, error) {
	if len(blob) == 0 {
		return nil, fmt.Errorf("empty blob")
	}
	if len(blob) > themecss.MaxCompressedBytes {
		return nil, fmt.Errorf("compressed blob exceeds %d bytes", themecss.MaxCompressedBytes)
	}
	zr, err := gzip.NewReader(bytes.NewReader(blob))
	if err != nil {
		return nil, fmt.Errorf("malformed gzip: %w", err)
	}
	defer zr.Close()
	limited := io.LimitReader(zr, int64(themecss.MaxSourceBytes)+1)
	out, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("gzip read: %w", err)
	}
	if len(out) > themecss.MaxSourceBytes {
		return nil, fmt.Errorf("decompressed source exceeds %d bytes", themecss.MaxSourceBytes)
	}
	var extra [1]byte
	n, err := zr.Read(extra[:])
	if n > 0 {
		return nil, fmt.Errorf("trailing gzip data")
	}
	if err != nil && err != io.EOF {
		return nil, fmt.Errorf("gzip trailer: %w", err)
	}
	return out, nil
}

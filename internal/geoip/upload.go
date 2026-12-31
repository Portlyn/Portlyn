package geoip

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
)

// MaxUploadBytes limits an upload as it arrives and once it is unpacked.
const MaxUploadBytes = maxFileBytes

// Upload is a file from an admin. It is stored in the database, so that every
// hub gets it and a backup contains it.
type Upload struct {
	Kind   Kind
	SHA256 string
	Packed []byte
}

// ReadUpload takes a database as it is or packed with gzip. It finds out by
// itself whether it holds countries or operators.
func ReadUpload(body io.Reader) (*Upload, error) {
	return readUpload(body, minNodes)
}

func readUpload(body io.Reader, nodes uint) (*Upload, error) {
	buffered := bufio.NewReader(body)
	content, err := unpack(buffered)
	if err != nil {
		return nil, err
	}
	reader, err := maxminddb.OpenBytes(content)
	if err != nil {
		return nil, errors.New("this is not an .mmdb file")
	}
	kind, err := inspect(reader, nodes, time.Now())
	if err != nil {
		return nil, err
	}
	var packed bytes.Buffer
	writer := gzip.NewWriter(&packed)
	if _, err := writer.Write(content); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(content)
	return &Upload{Kind: kind, SHA256: hex.EncodeToString(sum[:]), Packed: packed.Bytes()}, nil
}

func unpack(body *bufio.Reader) ([]byte, error) {
	var source io.Reader = body
	if magic, _ := body.Peek(2); bytes.Equal(magic, []byte{0x1f, 0x8b}) {
		unpacked, err := gzip.NewReader(body)
		if err != nil {
			return nil, err
		}
		source = unpacked
	}
	content, err := io.ReadAll(io.LimitReader(source, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(content) > maxFileBytes {
		return nil, errTooLarge
	}
	return content, nil
}

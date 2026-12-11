package parsing

import (
	"bytes"

	"github.com/tomwright/dasel/v3/model"
)

var readers = map[Format]NewReaderFn{}

type ReaderOptions struct {
	Ext map[string]string
}

// DefaultReaderOptions returns the default reader options.
func DefaultReaderOptions() ReaderOptions {
	return ReaderOptions{
		Ext: make(map[string]string),
	}
}

// Reader reads a value from a byte slice.
type Reader interface {
	// Read reads a value from a byte slice.
	Read([]byte) (*model.Value, error)
}

// NewReaderFn is a function that creates a new reader.
type NewReaderFn func(options ReaderOptions) (Reader, error)

// RegisterReader registers a new reader for the format.
func RegisterReader(format Format, fn NewReaderFn) {
	readers[format] = fn
}

// utf8BOM is the UTF-8 byte order mark, which some tools write at the start of
// a document. It is not part of the document: a reader that is handed one either
// fails (JSON, TOML) or keeps it in the first key or value (CSV, XML), so it is
// trimmed before the reader for the format runs.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// bomTrimmingReader trims a leading UTF-8 byte order mark from the input before
// passing it on to the reader for the format.
type bomTrimmingReader struct {
	Reader
}

// Read reads a value from a byte slice, ignoring a leading UTF-8 byte order mark.
func (r bomTrimmingReader) Read(data []byte) (*model.Value, error) {
	return r.Reader.Read(bytes.TrimPrefix(data, utf8BOM))
}

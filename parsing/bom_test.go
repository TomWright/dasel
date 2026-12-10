package parsing_test

import (
	"testing"

	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/csv"
	"github.com/tomwright/dasel/v3/parsing/hcl"
	"github.com/tomwright/dasel/v3/parsing/ini"
	"github.com/tomwright/dasel/v3/parsing/json"
	"github.com/tomwright/dasel/v3/parsing/kdl"
	"github.com/tomwright/dasel/v3/parsing/toml"
	"github.com/tomwright/dasel/v3/parsing/xml"
	"github.com/tomwright/dasel/v3/parsing/yaml"
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// readDocument reads the data with the reader for the format and returns the
// value as a string, or the error the reader reported.
func readDocument(t *testing.T, format parsing.Format, data []byte) string {
	t.Helper()

	reader, err := format.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatalf("could not create %s reader: %v", format, err)
	}
	value, err := reader.Read(data)
	if err != nil {
		return "error: " + err.Error()
	}
	return value.String()
}

// TestReadersIgnoreUTF8BOM checks that a leading UTF-8 byte order mark does not
// change what the readers of the formats see.
func TestReadersIgnoreUTF8BOM(t *testing.T) {
	documents := map[parsing.Format]string{
		csv.CSV:   "a,b\n1,2\n",
		hcl.HCL:   "a = 1\n",
		ini.INI:   "a: 1\n",
		json.JSON: `{"a":1}`,
		kdl.KDL:   "a 1\n",
		toml.TOML: "a = 1\n",
		xml.XML:   "<r><b>2</b></r>",
		yaml.YAML: "a: 1\n",
	}

	for format, document := range documents {
		plain := readDocument(t, format, []byte(document))
		if len(plain) >= len("error: ") && plain[:len("error: ")] == "error: " {
			t.Fatalf("%s reader failed on the document without a BOM: %s", format, plain)
		}

		withBOM := readDocument(t, format, append(append([]byte{}, utf8BOM...), []byte(document)...))
		if withBOM != plain {
			t.Errorf("%s reader with a UTF-8 BOM = %q, want %q", format, withBOM, plain)
		}
	}
}

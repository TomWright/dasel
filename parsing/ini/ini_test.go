package ini_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/ini"
)

func TestIni(t *testing.T) {
	doc := []byte(`app_mode = development

[paths]
data = /home/git/grafana

[server]
protocol       = http
http_port      = 9999
enforce_domain = true

[profile testing]
something = foo
`)
	reader, err := ini.INI.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	writer, err := ini.INI.NewWriter(parsing.DefaultWriterOptions())
	if err != nil {
		t.Fatal(err)
	}

	value, err := reader.Read(doc)
	if err != nil {
		t.Fatal(err)
	}

	newDoc, err := writer.Write(value)
	if err != nil {
		t.Fatal(err)
	}

	if string(doc) != string(newDoc) {
		t.Fatalf("expected %s, got %s...\n%s", string(doc), string(newDoc), cmp.Diff(string(doc), string(newDoc)))
	}
}

// The reader keeps [server.tls] both at the top level and inside [server].
// Writing used to emit that nested copy as a second section, [server server.tls].
func TestIni_DottedSectionIsNotDuplicated(t *testing.T) {
	doc := []byte(`[server]
port = 80

[server.tls]
cert = a.pem
`)
	reader, err := ini.INI.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	writer, err := ini.INI.NewWriter(parsing.DefaultWriterOptions())
	if err != nil {
		t.Fatal(err)
	}

	value, err := reader.Read(doc)
	if err != nil {
		t.Fatal(err)
	}
	newDoc, err := writer.Write(value)
	if err != nil {
		t.Fatal(err)
	}
	if string(doc) != string(newDoc) {
		t.Fatalf("expected %s, got %s...\n%s", string(doc), string(newDoc), cmp.Diff(string(doc), string(newDoc)))
	}
}

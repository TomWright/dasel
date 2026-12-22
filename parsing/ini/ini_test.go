package ini_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/tomwright/dasel/v3/model"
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

func TestIniWriter_FloatsUseDecimalFormat(t *testing.T) {
	value := model.NewMapValue()
	for k, f := range map[string]float64{
		"price": 1234567.89,
		"big":   10000000000.1,
		"small": 0.00001,
	} {
		if err := value.SetMapKey(k, model.NewFloatValue(f)); err != nil {
			t.Fatal(err)
		}
	}

	writer, err := ini.INI.NewWriter(parsing.DefaultWriterOptions())
	if err != nil {
		t.Fatal(err)
	}
	out, err := writer.Write(value)
	if err != nil {
		t.Fatal(err)
	}

	// go-ini pads keys to align the "=", so match on the values.
	for _, want := range []string{
		"1234567.89",
		"10000000000.1",
		"0.00001",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
	if strings.Contains(string(out), "e+") || strings.Contains(string(out), "1e-05") {
		t.Errorf("expected decimal notation, got:\n%s", out)
	}
}

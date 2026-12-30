package xml_test

import (
	"strings"
	"testing"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	jsonfmt "github.com/tomwright/dasel/v3/parsing/json"
	"github.com/tomwright/dasel/v3/parsing/xml"
)

func TestXmlWriter_Compact(t *testing.T) {
	r, err := xml.XML.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	opts := parsing.DefaultWriterOptions()
	opts.Compact = true
	w, err := xml.XML.NewWriter(opts)
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	data, err := r.Read([]byte(`<Document>
  <Sender>Ivanov</Sender>
  <Content>Hello</Content>
</Document>
`))
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	xmlBytes, err := w.Write(data)
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	expected := "<Document><Sender>Ivanov</Sender><Content>Hello</Content></Document>\n"
	if string(xmlBytes) != expected {
		t.Fatalf("Expected:\n%s\nGot:\n%s", expected, string(xmlBytes))
	}
}

func TestXmlWriter_CompactWithPI(t *testing.T) {
	r, err := xml.XML.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	opts := parsing.DefaultWriterOptions()
	opts.Compact = true
	w, err := xml.XML.NewWriter(opts)
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	data, err := r.Read([]byte(`<?xml version="1.0" encoding="utf-8"?>
<Root>
  <Name>Test</Name>
</Root>
`))
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	xmlBytes, err := w.Write(data)
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	expected := `<?xml version="1.0" encoding="utf-8"?><Root><Name>Test</Name></Root>` + "\n"
	if string(xmlBytes) != expected {
		t.Fatalf("Expected:\n%s\nGot:\n%s", expected, string(xmlBytes))
	}
}

func TestXmlWriter_CompactWithComments(t *testing.T) {
	r, err := xml.XML.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	opts := parsing.DefaultWriterOptions()
	opts.Compact = true
	w, err := xml.XML.NewWriter(opts)
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	data, err := r.Read([]byte(`<!-- top comment -->
<Root>
  <!-- child comment -->
  <Name>Test</Name>
</Root>
`))
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	xmlBytes, err := w.Write(data)
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	got := string(xmlBytes)
	// Compact output should contain all elements and comments
	for _, substr := range []string{"<!-- top comment -->", "<!-- child comment -->", "<Root>", "<Name>Test</Name>", "</Root>"} {
		if !strings.Contains(got, substr) {
			t.Fatalf("Expected output to contain %q, got:\n%s", substr, got)
		}
	}
	// Should not contain indentation whitespace (check content before trailing newline)
	trimmed := strings.TrimSuffix(got, "\n")
	if strings.Contains(trimmed, "\n  ") {
		t.Fatalf("Compact output should not contain indentation, got:\n%s", got)
	}
}

func TestXmlReader_Write(t *testing.T) {
	t.Run("nested xml elements", func(t *testing.T) {
		r, err := xml.XML.NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}

		w, err := xml.XML.NewWriter(parsing.DefaultWriterOptions())
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}

		data, err := r.Read([]byte(`<Document>
  <Sender>Ivanov</Sender>
  <In_N_Document>
    <N_Document>1024</N_Document>
    <Date_Reg>2024-06-21T15:07:29.0451517+03:00</Date_Reg>
  </In_N_Document>
  <Out_N_Document>
    <N_Document>2043</N_Document>
    <Date_Reg>2024-05-01T00:00:00</Date_Reg>
  </Out_N_Document>
  <Content>Skzzkz</Content>
  <DSP>true</DSP>
</Document>
`))
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}

		xmlBytes, err := w.Write(data)
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}

		expected := `<Document>
  <Sender>Ivanov</Sender>
  <In_N_Document>
    <N_Document>1024</N_Document>
    <Date_Reg>2024-06-21T15:07:29.0451517+03:00</Date_Reg>
  </In_N_Document>
  <Out_N_Document>
    <N_Document>2043</N_Document>
    <Date_Reg>2024-05-01T00:00:00</Date_Reg>
  </Out_N_Document>
  <Content>Skzzkz</Content>
  <DSP>true</DSP>
</Document>
`
		if string(xmlBytes) != expected {
			t.Fatalf("Expected:\n%s\nGot:\n%s", expected, string(xmlBytes))
		}
	})

	t.Run("nested xml elements with processing instruction", func(t *testing.T) {
		r, err := xml.XML.NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}

		w, err := xml.XML.NewWriter(parsing.DefaultWriterOptions())
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}

		data, err := r.Read([]byte(`<?xml version="1.0" encoding="utf-8" standalone="yes"?>
<Document>
  <Sender>Ivanov</Sender>
  <In_N_Document>
    <N_Document>1024</N_Document>
    <Date_Reg>2024-06-21T15:07:29.0451517+03:00</Date_Reg>
  </In_N_Document>
  <Out_N_Document>
    <N_Document>2043</N_Document>
    <Date_Reg>2024-05-01T00:00:00</Date_Reg>
  </Out_N_Document>
  <Content>Skzzkz</Content>
  <DSP>true</DSP>
</Document>
`))
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}

		doc, err := data.GetMapKey("Document")
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}
		docProcessingInstructions, ok := doc.MetadataValue("xml_processing_instructions")
		if !ok || docProcessingInstructions == nil {
			t.Fatalf("Expected processing instructions on Document element")
		}

		jsonBytes, err := w.Write(data)
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}

		expected := `<?xml version="1.0" encoding="utf-8" standalone="yes"?>
<Document>
  <Sender>Ivanov</Sender>
  <In_N_Document>
    <N_Document>1024</N_Document>
    <Date_Reg>2024-06-21T15:07:29.0451517+03:00</Date_Reg>
  </In_N_Document>
  <Out_N_Document>
    <N_Document>2043</N_Document>
    <Date_Reg>2024-05-01T00:00:00</Date_Reg>
  </Out_N_Document>
  <Content>Skzzkz</Content>
  <DSP>true</DSP>
</Document>
`
		if string(jsonBytes) != expected {
			t.Fatalf("Expected:\n%s\nGot:\n%s", expected, string(jsonBytes))
		}
	})

	t.Run("encode attributes", func(t *testing.T) {
		w, err := xml.XML.NewWriter(parsing.DefaultWriterOptions())
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}

		toEncode := model.NewMapValue()
		foo := model.NewMapValue()
		_ = foo.SetMapKey("-fiz", model.NewStringValue("hello"))
		_ = foo.SetMapKey("bar", model.NewStringValue(""))
		_ = toEncode.SetMapKey("foo", foo)

		got, err := w.Write(toEncode)
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}
		exp := []byte(`<foo fiz="hello">
  <bar></bar>
</foo>
`)
		if string(got) != string(exp) {
			t.Errorf("Expected:\n%s\nGot:\n%s", string(exp), string(got))
		}
	})

	t.Run("invalid element name", func(t *testing.T) {
		w, err := xml.XML.NewWriter(parsing.DefaultWriterOptions())
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}

		toEncode := model.NewMapValue()
		_ = toEncode.SetMapKey("<", model.NewStringValue("value"))
		_, err = w.Write(toEncode)
		if err == nil {
			t.Fatal("Expected error for invalid XML element name, got nil")
		}
		if !strings.Contains(err.Error(), `"<"`) || !strings.Contains(err.Error(), "not a valid XML element name") {
			t.Fatalf("Expected error to mention the offending key, got: %s", err)
		}
	})

	t.Run("invalid element name ampersand", func(t *testing.T) {
		w, err := xml.XML.NewWriter(parsing.DefaultWriterOptions())
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}

		toEncode := model.NewMapValue()
		_ = toEncode.SetMapKey("&", model.NewStringValue("value"))
		_, err = w.Write(toEncode)
		if err == nil {
			t.Fatal("Expected error for invalid XML element name, got nil")
		}
		if !strings.Contains(err.Error(), `"&"`) || !strings.Contains(err.Error(), "not a valid XML element name") {
			t.Fatalf("Expected error to mention the offending key, got: %s", err)
		}
	})

	t.Run("invalid element name with space", func(t *testing.T) {
		w, err := xml.XML.NewWriter(parsing.DefaultWriterOptions())
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}

		toEncode := model.NewMapValue()
		_ = toEncode.SetMapKey("foo bar", model.NewStringValue("value"))
		_, err = w.Write(toEncode)
		if err == nil {
			t.Fatal("Expected error for invalid XML element name, got nil")
		}
		if !strings.Contains(err.Error(), `"foo bar"`) || !strings.Contains(err.Error(), "not a valid XML element name") {
			t.Fatalf("Expected error to mention the offending key, got: %s", err)
		}
	})

	t.Run("invalid attribute name", func(t *testing.T) {
		w, err := xml.XML.NewWriter(parsing.DefaultWriterOptions())
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}

		toEncode := model.NewMapValue()
		child := model.NewMapValue()
		_ = child.SetMapKey("-<", model.NewStringValue("value"))
		_ = toEncode.SetMapKey("foo", child)
		_, err = w.Write(toEncode)
		if err == nil {
			t.Fatal("Expected error for invalid XML attribute name, got nil")
		}
		if !strings.Contains(err.Error(), "invalid XML attribute name") || !strings.Contains(err.Error(), `"-<"`) {
			t.Fatalf("Expected error to mention the offending attribute key, got: %s", err)
		}
	})

	t.Run("encode cdata", func(t *testing.T) {
		w, err := xml.XML.NewWriter(parsing.DefaultWriterOptions())
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}
		toEncode := model.NewMapValue()
		_ = toEncode.SetMapKey("foo", model.NewStringValue("<bar>baz</bar>"))
		got, err := w.Write(toEncode)
		if err != nil {
			t.Fatalf("Unexpected error: %s", err)
		}
		// TODO : Change this to use CDATA sections rather than escaping.
		exp := []byte(`<foo>&lt;bar&gt;baz&lt;/bar&gt;</foo>
`)
		if string(got) != string(exp) {
			t.Errorf("Expected:\n%s\nGot:\n%s", string(exp), string(got))
		}
	})
}

func TestXmlWriter_Write_NonStringScalars(t *testing.T) {
	r, err := jsonfmt.JSON.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	w, err := xml.XML.NewWriter(parsing.DefaultWriterOptions())
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	data, err := r.Read([]byte(`{"a":{"i":3,"f":1.5,"b":true,"s":"x","-n":7}}`))
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	got, err := w.Write(data)
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}

	for _, want := range []string{"<i>3</i>", "<f>1.5</f>", "<b>true</b>", "<s>x</s>", `n="7"`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, got)
		}
	}
}

func TestXmlWriter_Write_RejectsTopLevelScalars(t *testing.T) {
	for _, input := range []string{`"hello"`, `""`, "3", "1.5", "true", "false", "0"} {
		t.Run(input, func(t *testing.T) {
			r, err := jsonfmt.JSON.NewReader(parsing.DefaultReaderOptions())
			if err != nil {
				t.Fatal(err)
			}
			data, err := r.Read([]byte(input))
			if err != nil {
				t.Fatal(err)
			}
			w, err := xml.XML.NewWriter(parsing.DefaultWriterOptions())
			if err != nil {
				t.Fatal(err)
			}
			got, err := w.Write(data)
			if err == nil {
				t.Fatalf("expected top-level scalar rejection, got %q", got)
			}
			if len(got) != 0 {
				t.Fatalf("expected no output on error, got %q", got)
			}
		})
	}
}

func TestXmlWriter_Write_NestedZeroAndFalse(t *testing.T) {
	for _, tt := range []struct{ input, want string }{
		{`{"a":{"i":0,"b":false}}`, "<a>\n  <i>0</i>\n  <b>false</b>\n</a>\n"},
		{`[0,false]`, "<root>0</root>\n\n<root>false</root>\n"},
	} {
		t.Run(tt.input, func(t *testing.T) {
			r, err := jsonfmt.JSON.NewReader(parsing.DefaultReaderOptions())
			if err != nil {
				t.Fatal(err)
			}
			data, err := r.Read([]byte(tt.input))
			if err != nil {
				t.Fatal(err)
			}
			w, err := xml.XML.NewWriter(parsing.DefaultWriterOptions())
			if err != nil {
				t.Fatal(err)
			}
			got, err := w.Write(data)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Fatalf("want %q, got %q", tt.want, got)
			}
		})
	}
}

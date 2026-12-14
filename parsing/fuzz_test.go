package parsing_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/tomwright/dasel/v3/parsing"
	_ "github.com/tomwright/dasel/v3/parsing/csv"
	_ "github.com/tomwright/dasel/v3/parsing/d"
	_ "github.com/tomwright/dasel/v3/parsing/hcl"
	_ "github.com/tomwright/dasel/v3/parsing/ini"
	_ "github.com/tomwright/dasel/v3/parsing/json"
	_ "github.com/tomwright/dasel/v3/parsing/kdl"
	_ "github.com/tomwright/dasel/v3/parsing/toml"
	_ "github.com/tomwright/dasel/v3/parsing/xml"
	_ "github.com/tomwright/dasel/v3/parsing/yaml"
)

// maxFuzzInput keeps inputs to a size where a slow read means a real problem
// rather than just a big document.
const maxFuzzInput = 64 * 1024

// fuzzDeadline is how long a single read and write may take before the input
// is reported as a hang.
const fuzzDeadline = 10 * time.Second

// fuzzReader checks that reading arbitrary input never panics, crashes or hangs,
// and that writing whatever was read never panics either. Errors are fine.
func fuzzReader(f *testing.F, format parsing.Format, seeds ...string) {
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > maxFuzzInput {
			t.Skip()
		}
		done := make(chan error, 1)
		go func() {
			done <- readAndWrite(format, data)
		}()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(fuzzDeadline):
			t.Fatalf("%s read/write did not finish within %s for input %q", format, fuzzDeadline, data)
		}
	})
}

func readAndWrite(format parsing.Format, data []byte) error {
	r, err := format.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		return fmt.Errorf("could not create %s reader: %w", format, err)
	}
	v, err := r.Read(data)
	if err != nil {
		return nil
	}
	for _, out := range []parsing.Format{format, "json"} {
		if out == "dasel" {
			// There is no dasel writer.
			continue
		}
		w, err := out.NewWriter(parsing.DefaultWriterOptions())
		if err != nil {
			return fmt.Errorf("could not create %s writer: %w", out, err)
		}
		_, _ = w.Write(v)
	}
	return nil
}

func FuzzJSONReader(f *testing.F) {
	fuzzReader(f, "json",
		`{"a":1,"b":[true,null,"x"],"c":{"d":1.5e3}}`,
		`[1, 2.5, -3, "é\n", {"k": []}]`,
		`"string"`,
		`{"a":{"b":{"c":[[[]]]}}}`,
	)
}

func FuzzYAMLReader(f *testing.F) {
	fuzzReader(f, "yaml",
		"a: 1\nb:\n  - x\n  - y: z\nc: !!float 1\n",
		"base: &b\n  x: 1\nchild:\n  <<: *b\n  y: 2\n",
		"---\na: 1\n---\nb: 2\n",
		"s: |\n  multi\n  line\nf: >-\n  folded\n  text\n",
		"[1, {a: b}, \"c\"]\n",
		"# head\n\n# a\na: 1 # inline\nb: # b\n    - x # x\n    # y\n    - y\n  # after\nc: [1, 2] # flow\n\n# foot\n",
		"# one\n---\na: &x 1 # anchor\nb: *x\n...\n# two\n---\n# empty\n",
	)
}

func FuzzTOMLReader(f *testing.F) {
	fuzzReader(f, "toml",
		"title = \"x\"\n[owner]\nname = \"a\"\ndob = 1979-05-27T07:32:00-08:00\n",
		"[[products]]\nname = \"a\"\n[[products]]\nname = \"b\"\n",
		"a.b.c = 1\n\"quoted key\" = [1, 2.5, true]\ninline = { x = 1, y = { z = 2 } }\n",
		"hex = 0xDEAD\noct = 0o17\nbin = 0b11\nf = 1e3\ninf = inf\n",
		"s = '''\nmulti\n'''\n",
		"# head\n\n# a\na = 1 # inline\n\n# t\n[t] # t inline\n# b\nb = [ # arr\n  1, # one\n  # two\n  2,\n]\n[[l]] # l\nx = 1\n\n# foot\n",
	)
}

func FuzzXMLReader(f *testing.F) {
	fuzzReader(f, "xml",
		`<root a="1"><b>text</b><b>more</b><c/></root>`,
		`<?xml version="1.0"?><a><![CDATA[x < y]]></a>`,
		`<a xmlns:x="u"><x:b x:c="d">1</x:b><!-- c --></a>`,
		"<!-- head -->\n<r>\n  <!-- a -->\n  <a>1</a> <!-- inline -->\n  <b><!-- inside -->text</b>\n  <c><!-- only --></c>\n</r>\n<!-- foot -->\n",
	)
}

func FuzzCSVReader(f *testing.F) {
	fuzzReader(f, "csv",
		"id,name\n1,Alice\n2,Bob\n",
		"a,b\n\"x, y\",\"he said \"\"hi\"\"\"\n",
		"a\n\"multi\nline\"\n",
	)
}

func FuzzINIReader(f *testing.F) {
	fuzzReader(f, "ini",
		"top = 1\n[a]\nx = 1\n[a.b]\ny = 2\n[a.b.c]\nz = 3\n",
		"; comment\n[section \"quoted\"]\nkey = value with = sign\n",
		"[s]\nmulti = \"\"\"line one\nline two\"\"\"\n",
		"; head\n\n# a\na = 1 ; inline\n\n[s] ; s\n# b\nb = x # b\n; after\n[s.c]\nd = C:\\\\\n\n; foot\n",
	)
}

func FuzzHCLReader(f *testing.F) {
	fuzzReader(f, "hcl",
		"a = 1\nb = \"x\"\nblock \"label\" {\n  c = [1, 2]\n  d = { e = true }\n}\n",
		"x = \"${var.a} and %{ if true }yes%{ endif }\"\n",
		"y = <<EOT\nheredoc\nEOT\n",
		"z = !(-(1 + 2) > 0) ? f(1) : [for v in [1] : v]\n",
		"# head\n\n// a\na = 1 # inline\n/* block */\nb \"x\" { # b\n  # c\n  c = [ # list\n    1, // one\n  ]\n}\nb \"y\" {}\n",
	)
}

func FuzzKDLReader(f *testing.F) {
	fuzzReader(f, "kdl",
		"node 1 2.5 \"x\" key=#true {\n  child #null\n}\n",
		"/-skipped\nouter {\n  /- inner\n  kept\n}\n",
		"raw #\"string\"#\n",
		"// head\n\n// a\na 1 // inline\n/* b */\nb { // b\n  /* nested /* c */ */\n  c 2\n  /- d 3\n}\n",
	)
}

func FuzzDaselReader(f *testing.F) {
	fuzzReader(f, "dasel",
		`{"a": 1, "b": [1, 2, {"c": true}]}`,
		`[1, "x", null, {"k": [[]]}]`,
	)
}

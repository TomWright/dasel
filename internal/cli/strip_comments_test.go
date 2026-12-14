package cli_test

import (
	"strings"
	"testing"

	"github.com/tomwright/dasel/v3/parsing"
)

func TestStripComments(t *testing.T) {
	// Each document is written without its comments, the same as the
	// document without them.
	tests := []struct {
		format string
		in     string
		out    string
	}{
		{
			format: "yaml",
			in: `# doc head

# a head
a: 1 # a inline
# b head
b:
    # c head
    c: [1, 2] # c inline
    d: # d inline
        - x # x inline
        # y head
        - y
    # after d

# doc foot
`,
			out: `a: 1
b:
    c: [1, 2]
    d:
        - x
        - y
`,
		},
		{
			format: "toml",
			in: `# doc head

# a head
a = 1 # a inline

# t head
[t] # t inline
# b head
b = [ # arr inline
  1, # one
  # two head
  2,
]
c = { x = 1 } # c inline

# doc foot
`,
			out: `a = 1

[t]
b = [1, 2]
c = {x = 1}
`,
		},
		{
			format: "hcl",
			in: `# doc head

// a head
a = 1 # a inline
/* block head */
block "x" { # block inline
  # b head
  b = [1, 2] // b inline
}
`,
			out: `a = 1
block {
  x {
    b = [1, 2]
  }
}
`,
		},
		{
			format: "ini",
			in: `; doc head

# a head
a = 1 ; a inline

; s head
[s] ; s inline
# b head
b = x # b inline
; after b

; doc foot
`,
			out: `a = 1

[s]
b = x
`,
		},
		{
			format: "kdl",
			in: `// doc head

// a head
a 1 // a inline
/* b head */
b { // b inline
  // c head
  c 2
}
`,
			out: `a 1
b c=2
`,
		},
		{
			format: "xml",
			in: `<!-- doc head -->
<root>
  <!-- a head -->
  <a>1</a> <!-- a inline -->
  <b>
    <!-- inside b -->
    text
  </b>
  <c><!-- only comment --></c>
</root>
`,
			out: `<root>
  <a>1</a>
  <b>
    text
  </b>
  <c></c>
</root>
`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.format, runTest(testCase{
			args:   []string{"-i", tc.format, "--strip-comments"},
			in:     []byte(tc.in),
			stdout: []byte(tc.out),
		}))
	}

	t.Run("converting", runTest(testCase{
		args: []string{"-i", "yaml", "-o", "toml", "--strip-comments"},
		in:   []byte(tests[0].in),
		stdout: []byte(`a = 1

[b]
c = [1, 2]
d = ['x', 'y']
`),
	}))

	t.Run("compact xml", runTest(testCase{
		args:   []string{"-i", "xml", "--compact", "--strip-comments"},
		in:     []byte("<!-- doc -->\n<r><!-- a head --><a>1</a></r>\n"),
		stdout: []byte("<r><a>1</a></r>\n"),
	}))

	t.Run("values read by the query", runTest(testCase{
		args:   []string{"-i", "yaml", "--strip-comments", `parse("yaml", "# head\nx: 1 # inline\n")`},
		stdout: []byte("x: 1\n"),
	}))

	t.Run("selection", runTest(testCase{
		args: []string{"-i", "yaml", "--strip-comments", "b"},
		in:   []byte(tests[0].in),
		stdout: []byte(`c: [1, 2]
d:
    - x
    - y
`),
	}))

	t.Run("the values keep their comments", func(t *testing.T) {
		reader, err := parsing.Format("yaml").NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatal(err)
		}
		value, err := reader.Read([]byte("# head\nx: 1 # inline\n"))
		if err != nil {
			t.Fatal(err)
		}
		opts := parsing.DefaultWriterOptions()
		opts.StripComments = true
		stripping, err := parsing.Format("yaml").NewWriter(opts)
		if err != nil {
			t.Fatal(err)
		}
		writer, err := parsing.Format("yaml").NewWriter(parsing.DefaultWriterOptions())
		if err != nil {
			t.Fatal(err)
		}
		stripped, err := stripping.Write(value)
		if err != nil {
			t.Fatal(err)
		}
		if string(stripped) != "x: 1\n" {
			t.Errorf("expected comments to be stripped, got %q", stripped)
		}
		kept, err := writer.Write(value)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(kept), "# head") || !strings.Contains(string(kept), "# inline") {
			t.Errorf("expected comments to be kept, got %q", kept)
		}
	})
}

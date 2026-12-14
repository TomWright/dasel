package ini_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/ini"
	"github.com/tomwright/dasel/v3/parsing/yaml"
)

func writeINI(t *testing.T, v *model.Value) string {
	t.Helper()
	w, err := ini.INI.NewWriter(parsing.DefaultWriterOptions())
	if err != nil {
		t.Fatal(err)
	}
	out, err := w.Write(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestIniComments_Read(t *testing.T) {
	root := readINI(t, `[DEFAULT] ; default inline
top = 1

[ s ] ; spaced inline
; before k
k = v ; k inline
bt = `+"`a;b#c`"+` ; bt inline
dq = "a \"#x\" b" ; dq inline
sq = 'a;b' ; sq inline
cont = a \
  b ; part of the value
tq = """l1
; part of the value
l2""" ; tq inline
last = 1

[empty]
; only in empty

[after]
x = 1
`)

	tests := []struct {
		name  string
		path  []string
		value string
		exp   model.Comments
	}{
		{name: "root", exp: model.Comments{Inline: "default inline"}},
		{name: "spaced section", path: []string{" s "}, exp: model.Comments{Inline: "spaced inline"}},
		{name: "k", path: []string{" s ", "k"}, value: "v", exp: model.Comments{Before: []string{"before k"}, Inline: "k inline"}},
		{name: "backtick quoted", path: []string{" s ", "bt"}, value: "a;b#c", exp: model.Comments{Inline: "bt inline"}},
		{name: "escaped double quotes", path: []string{" s ", "dq"}, value: `"a \"#x\" b"`, exp: model.Comments{Inline: "dq inline"}},
		{name: "single quotes", path: []string{" s ", "sq"}, value: "a;b", exp: model.Comments{Inline: "sq inline"}},
		{name: "continuation", path: []string{" s ", "cont"}, value: "a b ; part of the value", exp: model.Comments{}},
		{name: "triple quotes", path: []string{" s ", "tq"}, value: "l1\n; part of the value\nl2", exp: model.Comments{Inline: "tq inline"}},
		{name: "last", path: []string{" s ", "last"}, value: "1", exp: model.Comments{}},
		{name: "empty section", path: []string{"empty"}, exp: model.Comments{After: []string{"only in empty"}}},
		{name: "after", path: []string{"after"}, exp: model.Comments{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := getPath(t, root, tc.path...)
			if tc.value != "" {
				s, err := v.StringValue()
				if err != nil {
					t.Fatal(err)
				}
				if s != tc.value {
					t.Errorf("expected value %q, got %q", tc.value, s)
				}
			}
			if diff := cmp.Diff(tc.exp, v.Comments()); diff != "" {
				t.Errorf("unexpected comments (-want +got):\n%s", diff)
			}
		})
	}
}

func TestIniComments_RoundTrip(t *testing.T) {
	tests := []struct {
		name string
		in   string
		out  string
	}{
		{
			name: "default section inline comment",
			in: `[DEFAULT] ; c
k = v

[s]
j = 1
`,
		},
		{
			name: "empty default section inline comment",
			in: `[DEFAULT] ; c

[s]
j = 1
`,
		},
		{
			name: "empty section",
			in: `[a]
; only in a

[b]
y = 1
`,
		},
		{
			name: "quoted values",
			in: "[s]\n" +
				"bt = `a;b` ; bt\n" +
				"tq = \"\"\"has `x`\"\"\" ; tq\n" +
				"ml = \"\"\"l1\nl2\"\"\" ; ml\n" +
				"sp = \" padded \" ; sp\n",
		},
		{
			name: "quoted key names",
			in: "[s]\n" +
				"; about ab\n" +
				"\"a b\" = 1 ; ab\n" +
				"`c=d` = 2 ; cd\n" +
				"\"\"\"e`f\"\"\" = 3 ; ef\n",
			out: "[s]\n" +
				"; about ab\n" +
				"a b       = 1 ; ab\n" +
				"`c=d`     = 2 ; cd\n" +
				"\"\"\"e`f\"\"\" = 3 ; ef\n",
		},
		{
			// The default section's header is the document's, which is
			// never empty, so the comment isn't moved to the end of it.
			name: "a comment after an empty default section",
			in: `[DEFAULT]
; c

[s]
y = 2
`,
			out: `; c
[s]
y = 2
`,
		},
		{
			name: "a comment after a section header, followed by a blank line",
			in: `[s]
; about a

a = 1
`,
			out: `[s]
; about a
a = 1
`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			exp := tc.out
			if exp == "" {
				exp = tc.in
			}
			got := writeINI(t, readINI(t, tc.in))
			if diff := cmp.Diff(exp, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
		})
	}
}

// Inline comments that would change the value read back are written on the
// line before the value instead.
func TestIniComments_ValuesAreKept(t *testing.T) {
	r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	src, err := r.Read([]byte(`sec: # see [x]
  bt: "a;b" # see ` + "`x`" + `
  ml: "l1\nl2" # has """ q
  tq: "a` + "`" + `b" # has """ too
  cont: "1" # ends with \
  sq: "'a" # opens a quote
  ok: "a;b" # fine
`))
	if err != nil {
		t.Fatal(err)
	}
	out := writeINI(t, src)
	exp := "; see [x]\n" +
		"[sec]\n" +
		"; see `x`\n" +
		"bt   = `a;b`\n" +
		"; has \"\"\" q\n" +
		"ml   = \"\"\"l1\nl2\"\"\"\n" +
		"; has \"\"\" too\n" +
		"tq   = \"\"\"a`b\"\"\"\n" +
		"; ends with \\\n" +
		"cont = 1\n" +
		"; opens a quote\n" +
		"sq   = 'a\n" +
		"ok   = `a;b` ; fine\n"
	if diff := cmp.Diff(exp, out); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}

	read := readINI(t, out)
	for key, want := range map[string]string{
		"bt":   "a;b",
		"ml":   "l1\nl2",
		"tq":   "a`b",
		"cont": "1",
		"sq":   "'a",
		"ok":   "a;b",
	} {
		got, err := getPath(t, read, "sec", key).StringValue()
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: expected %q, got %q", key, want, got)
		}
	}
}

// The writer quotes values, and handles section and key names, as go-ini does.
func TestIniWriter_MatchesGoIni(t *testing.T) {
	t.Run("quoting", func(t *testing.T) {
		v := model.NewMapValue()
		for _, kv := range []struct{ k, v string }{
			{"dq", `"wrapped"`},
			{"sq", `'wrapped'`},
			{"tq", `"""x`},
			{"inner", ` a" `},
			{"spaced", ` a `},
			{"bs", `ends\`},
			{"bsq", `q"ends\`},
		} {
			if err := v.SetMapKey(kv.k, model.NewStringValue(kv.v)); err != nil {
				t.Fatal(err)
			}
		}
		exp := "dq     = `\"wrapped\"`\n" +
			"sq     = `'wrapped'`\n" +
			"tq     = `\"\"\"x`\n" +
			"inner  = ` a\" `\n" +
			"spaced = \" a \"\n" +
			"bs     = \"ends\\\"\n" +
			"bsq    = `q\"ends\\`\n"
		if diff := cmp.Diff(exp, writeINI(t, v)); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})

	t.Run("a value ending in a backslash reads back the same", func(t *testing.T) {
		// Unquoted, the backslash would carry the value on to the next line.
		r, err := ini.INI.NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatal(err)
		}
		v := model.NewMapValue()
		if err := v.SetMapKey("a", model.NewStringValue(`ends\`)); err != nil {
			t.Fatal(err)
		}
		if err := v.SetMapKey("b", model.NewStringValue("next")); err != nil {
			t.Fatal(err)
		}
		got, err := r.Read([]byte(writeINI(t, v)))
		if err != nil {
			t.Fatal(err)
		}
		for k, exp := range map[string]string{"a": `ends\`, "b": "next"} {
			gotV, err := got.GetMapKey(k)
			if err != nil {
				t.Fatal(err)
			}
			if s, _ := gotV.StringValue(); s != exp {
				t.Errorf("expected %s to be %q, got %q", k, exp, s)
			}
		}
	})

	t.Run("sections with the same name are written once", func(t *testing.T) {
		r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatal(err)
		}
		v, err := r.Read([]byte(`a:
  b:
    x: 1
  y: 2
a b:
  z: 3
  x: 4
DEFAULT:
  d: 5
`))
		if err != nil {
			t.Fatal(err)
		}
		exp := `d = 5

[a]
y = 2

[a b]
x = 4
z = 3
`
		if diff := cmp.Diff(exp, writeINI(t, v)); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})

	t.Run("empty names", func(t *testing.T) {
		w, err := ini.INI.NewWriter(parsing.DefaultWriterOptions())
		if err != nil {
			t.Fatal(err)
		}
		key := model.NewMapValue()
		if err := key.SetMapKey("", model.NewStringValue("x")); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(key); err == nil || err.Error() != "failed to create key : error creating new key: empty key name" {
			t.Errorf("unexpected error: %v", err)
		}
		section := model.NewMapValue()
		if err := section.SetMapKey("", model.NewMapValue()); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(section); err == nil || err.Error() != "failed to create section : empty section name" {
			t.Errorf("unexpected error: %v", err)
		}
	})
}

// Comments after a section and after its last key, such as from a nested map
// in YAML, are written together, so they stay after the section when read
// back rather than moving to the next one.
func TestIniComments_AfterSectionAndLastKey(t *testing.T) {
	root, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	v, err := root.Read([]byte(`s:
  k: v
  # kA
# sA

t:
  x: 1
`))
	if err != nil {
		t.Fatal(err)
	}
	exp := `[s]
k = v
; kA
; sA

[t]
x = 1
`
	got := writeINI(t, v)
	if diff := cmp.Diff(exp, got); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
	if again := writeINI(t, readINI(t, got)); again != got {
		t.Errorf("output changed when read back (-first +second):\n%s", cmp.Diff(got, again))
	}
}

// A DEFAULT map from another format is the default section, whose comments
// are written where the document's are.
func TestIniComments_DefaultSectionFromYAML(t *testing.T) {
	tests := []struct {
		name, in, exp string
	}{
		{
			name: "with keys",
			in: `# C1
DEFAULT: # C2
  x: 1 # C3
# C4

s:
  y: 2
`,
			exp: `; C1

[DEFAULT] ; C2
x = 1 ; C3
; C4

[s]
y = 2
`,
		},
		{
			name: "with no keys",
			in: `# C1
DEFAULT: {} # C2
# C4

s:
  y: 2
`,
			exp: `; C1
; C4

[DEFAULT] ; C2

[s]
y = 2
`,
		},
	}
	r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v, err := r.Read([]byte(tc.in))
			if err != nil {
				t.Fatal(err)
			}
			got := writeINI(t, v)
			if diff := cmp.Diff(tc.exp, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
			if again := writeINI(t, readINI(t, got)); again != got {
				t.Errorf("output changed when read back (-first +second):\n%s", cmp.Diff(got, again))
			}
		})
	}
}

// Selecting a section writes the comments within it, but not the comments
// around it.
func TestIniComments_Selected(t *testing.T) {
	root := readINI(t, `; doc head

; a head
a = 1 ; a inline

; s head
[s] ; s inline
; k head
k = 1 ; k inline
; k after

; doc foot
`)
	s, err := root.GetMapKey("s")
	if err != nil {
		t.Fatal(err)
	}
	exp := "; k head\nk = 1 ; k inline\n; k after\n"
	if diff := cmp.Diff(exp, writeINI(t, s)); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
}

func TestIniComments_ChildSections(t *testing.T) {
	// A child section is also read within its parent, and written there as a
	// section of its own. Its comments stay with the section itself, so they
	// aren't repeated each time the document is read and written.
	in := `[parent]
; about parent
x = 1

; above child
[parent.child] ; child inline
; about k
k = v
`
	exp := `[parent]
; about parent
x = 1

[parent parent.child]
; about k
k = v

; above child
[parent.child] ; child inline
; about k
k = v
`
	got := writeINI(t, readINI(t, in))
	if diff := cmp.Diff(exp, got); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
	if again := writeINI(t, readINI(t, got)); again != got {
		t.Errorf("output changed when read back (-first +second):\n%s", cmp.Diff(got, again))
	}
}

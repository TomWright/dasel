package yaml_test

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/yaml"
)

type testCase struct {
	in     string
	assert func(t *testing.T, res *model.Value)
}

func (tc testCase) run(t *testing.T) {
	r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	res, err := r.Read([]byte(tc.in))
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	tc.assert(t, res)
}

type rwTestCase struct {
	in  string
	out string
}

func (tc rwTestCase) run(t *testing.T) {
	if tc.out == "" {
		tc.out = tc.in
	}
	r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	w, err := yaml.YAML.NewWriter(parsing.WriterOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	res, err := r.Read([]byte(tc.in))
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	out, err := w.Write(res)
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	if !bytes.Equal([]byte(tc.out), out) {
		t.Errorf("unexpected output: %s", cmp.Diff(tc.out, string(out)))
	}
}

func TestYamlWriter_Compact(t *testing.T) {
	r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	opts := parsing.DefaultWriterOptions()
	opts.Compact = true
	w, err := yaml.YAML.NewWriter(opts)
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	t.Run("map", func(t *testing.T) {
		res, err := r.Read([]byte("a: 1\nb: 2\n"))
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		out, err := w.Write(res)
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		expected := "{a: 1, b: 2}\n"
		if string(out) != expected {
			t.Errorf("expected %q, got %q", expected, string(out))
		}
	})

	t.Run("sequence", func(t *testing.T) {
		res, err := r.Read([]byte("- 1\n- 2\n- 3\n"))
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		out, err := w.Write(res)
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		expected := "[1, 2, 3]\n"
		if string(out) != expected {
			t.Errorf("expected %q, got %q", expected, string(out))
		}
	})

	t.Run("nested", func(t *testing.T) {
		res, err := r.Read([]byte("map:\n  key: value\nlist:\n  - item1\n  - item2\n"))
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		out, err := w.Write(res)
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		expected := "{map: {key: value}, list: [item1, item2]}\n"
		if string(out) != expected {
			t.Errorf("expected %q, got %q", expected, string(out))
		}
	})
}

// Strings that didn't come from a YAML document have no style to keep, so those
// that YAML 1.1 parsers would load as a bool or a number have to be quoted.
func TestYamlWriter_YAML11Strings(t *testing.T) {
	write := func(t *testing.T, value *model.Value) string {
		t.Helper()
		w, err := yaml.YAML.NewWriter(parsing.DefaultWriterOptions())
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		out, err := w.Write(value)
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		return string(out)
	}

	for _, s := range []string{
		"y", "Y", "yes", "Yes", "YES", "on", "On", "ON",
		"n", "N", "no", "No", "NO", "off", "Off", "OFF",
		"12:30:00", "1:30", "22:22", "-1:30", "190:20:30.15",
	} {
		t.Run("quoted "+s, func(t *testing.T) {
			if exp, got := fmt.Sprintf("%q\n", s), write(t, model.NewStringValue(s)); got != exp {
				t.Errorf("expected %q, got %q", exp, got)
			}
		})
	}

	for _, s := range []string{
		"yEs", "none", "yes please", "one", "offline",
		"8080:80", ":30", "a:30", "12:30 PM",
	} {
		t.Run("plain "+s, func(t *testing.T) {
			if exp, got := s+"\n", write(t, model.NewStringValue(s)); got != exp {
				t.Errorf("expected %q, got %q", exp, got)
			}
		})
	}

	t.Run("nested", func(t *testing.T) {
		list := model.NewSliceValue()
		if err := list.Append(model.NewStringValue("no")); err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		m := model.NewMapValue()
		if err := m.SetMapKey("countries", list); err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		if err := m.SetMapKey("open", model.NewStringValue("12:30:00")); err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		exp := "countries:\n    - \"no\"\nopen: \"12:30:00\"\n"
		if got := write(t, m); got != exp {
			t.Errorf("unexpected output: %s", cmp.Diff(exp, got))
		}
	})
}

func TestYamlValue_UnmarshalYAML(t *testing.T) {
	t.Run("simple key value", testCase{
		in: `name: Tom`,
		assert: func(t *testing.T, res *model.Value) {
			got, err := res.GetMapKey("name")
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}

			gotStr, err := got.StringValue()
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}

			if gotStr != "Tom" {
				t.Errorf("unexpected value: %s", gotStr)
			}
		},
	}.run)

	t.Run("multi document", testCase{
		in: `name: Tom
---
name: Jerry`,
		assert: func(t *testing.T, res *model.Value) {
			a, err := res.GetSliceIndex(0)
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			got, err := a.GetMapKey("name")
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			gotStr, err := got.StringValue()
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if gotStr != "Tom" {
				t.Errorf("unexpected value: %s", gotStr)
			}

			b, err := res.GetSliceIndex(1)
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			got, err = b.GetMapKey("name")
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			gotStr, err = got.StringValue()
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if gotStr != "Jerry" {
				t.Errorf("unexpected value: %s", gotStr)
			}
		},
	}.run)

	t.Run("multi document", testCase{
		in: `name: Tom
---
name: Jerry`,
		assert: func(t *testing.T, res *model.Value) {
			a, err := res.GetSliceIndex(0)
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			got, err := a.GetMapKey("name")
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			gotStr, err := got.StringValue()
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if gotStr != "Tom" {
				t.Errorf("unexpected value: %s", gotStr)
			}

			b, err := res.GetSliceIndex(1)
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			got, err = b.GetMapKey("name")
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			gotStr, err = got.StringValue()
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if gotStr != "Jerry" {
				t.Errorf("unexpected value: %s", gotStr)
			}
		},
	}.run)

	t.Run("multi document", rwTestCase{
		in: `name: Tom
---
name: Jerry
`,
	}.run)

	t.Run("generic", rwTestCase{
		in: `str: foo
int: 1
float: 1.1
bool: true
map:
    key: value
list:
    - item1
    - item2
`,
	}.run)

	t.Run("flow sequence", rwTestCase{
		in:  "key1: [value1,value2,value3,value4,value5]\nkey2: value6\n",
		out: "key1: [value1, value2, value3, value4, value5]\nkey2: value6\n",
	}.run)

	t.Run("flow mapping", rwTestCase{
		in: "env: {A: 1, B: 2}\n",
	}.run)

	t.Run("nested flow sequences", func(t *testing.T) {
		t.Run("inside a block sequence", rwTestCase{in: "- [1, 2]\n"}.run)
		t.Run("sequence of mappings", rwTestCase{in: "[{x: 1}]\n"}.run)
		t.Run("sequence of sequences", rwTestCase{in: "[[1, 2], [3]]\n"}.run)
	})

	// This test is technically wrong because we're only supporting the alias on read and not write.
	t.Run("alias", rwTestCase{
		in: `name: &name Tom
name2: *name
`,
		out: `name: Tom
name2: Tom
`,
	}.run)

	t.Run("null read write", rwTestCase{
		in: `name: null
`,
		out: `name: null
`,
	}.run)

	t.Run("null document read write", rwTestCase{
		in: `null
`,
		out: `null
`,
	}.run)

	t.Run("base numbers", func(t *testing.T) {
		t.Run("standard", rwTestCase{
			in: `10
`,
			out: `10
`,
		}.run)

		t.Run("zero", rwTestCase{
			in: `0
`,
			out: `0
`,
		}.run)

		t.Run("negative", rwTestCase{
			in: `-42
`,
			out: `-42
`,
		}.run)

		t.Run("hex lowercase", rwTestCase{
			in: `0x10
`,
			out: `16
`,
		}.run)

		t.Run("hex uppercase letters", rwTestCase{
			in: `0xff
`,
			out: `255
`,
		}.run)

		t.Run("octal", rwTestCase{
			in: `0o10
`,
			out: `8
`,
		}.run)

		t.Run("binary", rwTestCase{
			in: `0b10
`,
			out: `2
`,
		}.run)

		t.Run("leading zero is decimal", rwTestCase{
			in: `010
`,
			out: `10
`,
		}.run)

		t.Run("hex in map", rwTestCase{
			in: `val: 0x10
`,
			out: `val: 16
`,
		}.run)

		t.Run("octal in map", rwTestCase{
			in: `val: 0o77
`,
			out: `val: 63
`,
		}.run)

		t.Run("mixed types in map", rwTestCase{
			in: `dec: 42
hex: 0xff
oct: 0o77
bin: 0b1010
`,
			out: `dec: 42
hex: 255
oct: 63
bin: 10
`,
		}.run)

		t.Run("positive sign", rwTestCase{
			in: `+42
`,
			out: `42
`,
		}.run)

		t.Run("positive hex", rwTestCase{
			in: `+0x10
`,
			out: `16
`,
		}.run)

		t.Run("positive octal", rwTestCase{
			in: `+0o10
`,
			out: `8
`,
		}.run)

		t.Run("positive binary", rwTestCase{
			in: `+0b10
`,
			out: `2
`,
		}.run)

		t.Run("negative hex", rwTestCase{
			in: `-0x10
`,
			out: `-16
`,
		}.run)

		t.Run("negative octal", rwTestCase{
			in: `-0o10
`,
			out: `-8
`,
		}.run)

		t.Run("negative binary", rwTestCase{
			in: `-0b10
`,
			out: `-2
`,
		}.run)

		t.Run("underscore decimal", rwTestCase{
			in: `1_000
`,
			out: `1000
`,
		}.run)

		t.Run("underscore hex", rwTestCase{
			in: `0xFF_FF
`,
			out: `65535
`,
		}.run)

		t.Run("underscore binary", rwTestCase{
			in: `0b1010_1010
`,
			out: `170
`,
		}.run)
	})

	t.Run("core schema bools", func(t *testing.T) {
		t.Run("capitalised", rwTestCase{
			in:  "a: True\nb: TRUE\nc: False\nd: FALSE\n",
			out: "a: true\nb: true\nc: false\nd: false\n",
		}.run)
	})

	t.Run("core schema special floats", func(t *testing.T) {
		t.Run("lowercase", rwTestCase{
			in: "a: .inf\nb: -.inf\nc: .nan\n",
		}.run)
		t.Run("other spellings", rwTestCase{
			in:  "a: +.inf\nb: .Inf\nc: -.INF\nd: .NaN\ne: .NAN\n",
			out: "a: .inf\nb: .inf\nc: -.inf\nd: .nan\ne: .nan\n",
		}.run)
	})

	t.Run("old dasel special floats", func(t *testing.T) {
		t.Run("tagged", rwTestCase{
			in:  "a: !!float +Inf\nb: !!float -Inf\nc: !!float NaN\n",
			out: "a: .inf\nb: -.inf\nc: .nan\n",
		}.run)
		t.Run("values", testCase{
			in: "a: !!float +Inf\nb: !!float -Inf\nc: !!float NaN\n",
			assert: func(t *testing.T, res *model.Value) {
				for key, check := range map[string]func(float64) bool{
					"a": func(f float64) bool { return math.IsInf(f, 1) },
					"b": func(f float64) bool { return math.IsInf(f, -1) },
					"c": math.IsNaN,
				} {
					v, err := res.GetMapKey(key)
					if err != nil {
						t.Fatalf("unexpected error: %s", err)
					}
					f, err := v.FloatValue()
					if err != nil {
						t.Fatalf("unexpected error: %s", err)
					}
					if !check(f) {
						t.Errorf("unexpected value for %s: %v", key, f)
					}
				}
			},
		}.run)
		t.Run("invalid", func(t *testing.T) {
			r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if _, err := r.Read([]byte("a: !!float abc\n")); err == nil {
				t.Errorf("expected error")
			}
		})
	})

	// Whole number floats used to be written as e.g. 72, and go-yaml drops the
	// !!float tag for those, so they were read back as ints.
	t.Run("whole number floats", func(t *testing.T) {
		t.Run("keep a decimal point", rwTestCase{
			in: "a: 1.0\nb: 72.0\nc: -3.0\nd: 0.0\ne: -0.0\nf: 100000.0\n",
		}.run)
		t.Run("old dasel tagged", rwTestCase{
			in:  "a: !!float 1\nb: !!float 72\n",
			out: "a: 1.0\nb: 72.0\n",
		}.run)
		t.Run("fractions and exponents unchanged", rwTestCase{
			in: "a: 1.5\nb: -0.25\nc: 1e+06\nd: 1e+21\ne: 1.5e-07\n",
		}.run)
		t.Run("stay floats when read back", func(t *testing.T) {
			floats := []float64{1, 72, -3, 0, math.Copysign(0, -1), 100000, 1e6, 1e21, 1.5}
			doc := model.NewSliceValue()
			for _, f := range floats {
				if err := doc.Append(model.NewFloatValue(f)); err != nil {
					t.Fatalf("unexpected error: %s", err)
				}
			}
			w, err := yaml.YAML.NewWriter(parsing.DefaultWriterOptions())
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			out, err := w.Write(doc)
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			res, err := r.Read(out)
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			for i, want := range floats {
				v, err := res.GetSliceIndex(i)
				if err != nil {
					t.Fatalf("unexpected error: %s", err)
				}
				if !v.IsFloat() {
					t.Errorf("index %d: expected a float, got %s in output:\n%s", i, v.Type(), out)
					continue
				}
				got, err := v.FloatValue()
				if err != nil {
					t.Fatalf("unexpected error: %s", err)
				}
				if got != want || math.Signbit(got) != math.Signbit(want) {
					t.Errorf("index %d: expected %v, got %v", i, want, got)
				}
			}
		})
	})

	t.Run("yaml 1.1 bools tagged !!bool", func(t *testing.T) {
		t.Run("yes no on off", rwTestCase{
			in:  "a: !!bool yes\nb: !!bool Yes\nc: !!bool YES\nd: !!bool no\ne: !!bool NO\nf: !!bool on\ng: !!bool ON\nh: !!bool off\ni: !!bool Off\n",
			out: "a: true\nb: true\nc: true\nd: false\ne: false\nf: true\ng: true\nh: false\ni: false\n",
		}.run)
		t.Run("untagged stays a string", rwTestCase{
			in: "a: yes\nb: off\n",
		}.run)
		t.Run("keys stay plain", rwTestCase{
			in: "on:\n    push: 1\ny: 2\n12:30: 3\n",
		}.run)
		t.Run("untagged keeps its style", rwTestCase{
			in: "a: &a yes\nb: 'no'\nc: 12:30:00\nd:\n    - \"on\"\n    - off\ne: *a\n",
			// Aliases are expanded when written.
			out: "a: yes\nb: 'no'\nc: 12:30:00\nd:\n    - \"on\"\n    - off\ne: yes\n",
		}.run)
		t.Run("invalid", func(t *testing.T) {
			r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if _, err := r.Read([]byte("a: !!bool maybe\n")); err == nil {
				t.Errorf("expected error")
			}
		})
	})

	t.Run("bounded yaml expansion", func(t *testing.T) {
		in := `a: &a ["lol","lol","lol","lol","lol","lol","lol","lol","lol"]
b: &b [*a,*a,*a,*a,*a,*a,*a,*a,*a]
c: &c [*b,*b,*b,*b,*b,*b,*b,*b,*b]
d: &d [*c,*c,*c,*c,*c,*c,*c,*c,*c]
e: &e [*d,*d,*d,*d,*d,*d,*d,*d,*d]
f: &f [*e,*e,*e,*e,*e,*e,*e,*e,*e]
g: &g [*f,*f,*f,*f,*f,*f,*f,*f,*f]
h: &h [*g,*g,*g,*g,*g,*g,*g,*g,*g]
i: &i [*h,*h,*h,*h,*h,*h,*h,*h,*h]
`

		reader, err := parsing.Format("yaml").NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}

		var gotErr error

		maxWaitTime := 10 * time.Second
		gotErrCh := make(chan error)
		go func() {
			_, gotErr = reader.Read([]byte(in))
			gotErrCh <- gotErr
		}()

		select {
		case gotErr = <-gotErrCh:
			if gotErr == nil {
				t.Fatal("expected error, got nil")
			}
			if !errors.Is(gotErr, yaml.ErrYamlExpansionDepthExceeded) && !errors.Is(gotErr, yaml.ErrYamlExpansionBudgetExceeded) {
				t.Fatalf("unexpected error: %s", gotErr)
			}
		case <-time.After(maxWaitTime):
			t.Fatalf("expected error within %s, but did not get one", maxWaitTime)
		}
	})

	t.Run("alias metadata is preserved", func(t *testing.T) {
		r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}

		res, err := r.Read([]byte("name: &name Tom\nname2: *name\n"))
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}

		aliasValue, err := res.GetMapKey("name2")
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}

		got, ok := aliasValue.MetadataValue("yaml-alias")
		if !ok {
			t.Fatal("expected yaml-alias metadata to be set")
		}
		if got != "name" {
			t.Fatalf("unexpected yaml-alias metadata: %v", got)
		}
	})

	t.Run("yaml expansion depth boundary", func(t *testing.T) {
		reader, err := parsing.Format("yaml").NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}

		makeDoc := func(depth int) string {
			if depth == 0 {
				return "root0: &root0 [value]\nresult: *root0\n"
			}

			res := "root0: &root0 [value]\n"
			for i := 1; i <= depth; i++ {
				res += fmt.Sprintf("root%d: &root%d [*root%d]\n", i, i, i-1)
			}
			res += fmt.Sprintf("result: *root%d\n", depth)
			return res
		}

		depthLimit := 32
		for _, tc := range []struct {
			name    string
			depth   int
			wantErr bool
		}{
			{name: "within limit", depth: depthLimit - 2, wantErr: false},
			{name: "at limit", depth: depthLimit - 1, wantErr: false},
			{name: "over limit", depth: depthLimit, wantErr: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				res, err := reader.Read([]byte(makeDoc(tc.depth)))
				if tc.wantErr {
					if err == nil {
						t.Fatal("expected error, got nil")
					}
					if !errors.Is(err, yaml.ErrYamlExpansionDepthExceeded) {
						t.Fatalf("unexpected error: %v", err)
					}
					return
				}

				if err != nil {
					t.Fatalf("unexpected error: %s", err)
				}

				result, err := res.GetMapKey("result")
				if err != nil {
					t.Fatalf("unexpected error: %s", err)
				}
				for i := 0; i <= tc.depth; i++ {
					result, err = result.GetSliceIndex(0)
					if err != nil {
						t.Fatalf("unexpected error at nested index %d: %s", i, err)
					}
				}
				got, err := result.StringValue()
				if err != nil {
					t.Fatalf("unexpected error: %s", err)
				}
				if got != "value" {
					t.Fatalf("unexpected value: %s", got)
				}
			})
		}
	})

	t.Run("yaml expansion budget boundary", func(t *testing.T) {
		reader, err := parsing.Format("yaml").NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}

		makeDoc := func(aliasCount int) string {
			res := "root: &root value\nitems:\n"
			for i := 0; i < aliasCount; i++ {
				res += "  - *root\n"
			}
			return res
		}

		res, err := reader.Read([]byte(makeDoc(1000)))
		if err != nil {
			t.Fatalf("unexpected error at budget boundary: %s", err)
		}
		items, err := res.GetMapKey("items")
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		last, err := items.GetSliceIndex(999)
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		got, err := last.StringValue()
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		if got != "value" {
			t.Fatalf("unexpected value: %s", got)
		}

		_, err = reader.Read([]byte(makeDoc(1001)))
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !errors.Is(err, yaml.ErrYamlExpansionBudgetExceeded) {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("double quoted string", rwTestCase{
		in: `name: "Tom"
`,
	}.run)

	t.Run("single quoted string", rwTestCase{
		in: `name: 'Tom'
`,
	}.run)

	t.Run("literal block scalar", rwTestCase{
		in: `bio: |
    line1
    line2
`,
	}.run)

	t.Run("folded block scalar", rwTestCase{
		in: `bio: >
    line1
    line2
`,
		out: "bio: >\n    line1 line2\n",
	}.run)

	t.Run("mixed styles", rwTestCase{
		in: `plain: Tom
double: "Tom"
single: 'Tom'
`,
	}.run)

	t.Run("quoted timestamp string", rwTestCase{
		in: `date: "2025-09-30T23:19:51Z"
`,
	}.run)

	t.Run("plain string unchanged", rwTestCase{
		in: `name: Tom
`,
	}.run)

	t.Run("nested map with quoted values", rwTestCase{
		in: `user:
    name: "Tom"
    nick: 'T'
`,
	}.run)

	t.Run("quoted bool string", rwTestCase{
		in: `enabled: "true"
`,
	}.run)

	t.Run("single quoted bool string", rwTestCase{
		in: `enabled: 'false'
`,
	}.run)

	t.Run("quoted int string", rwTestCase{
		in: `port: "8080"
`,
	}.run)

	t.Run("quoted null string", rwTestCase{
		in: `value: "null"
`,
	}.run)

	t.Run("quoted float string", rwTestCase{
		in: `ratio: "1.5"
`,
	}.run)

	t.Run("quoted empty string", rwTestCase{
		in: `name: ""
`,
	}.run)

	t.Run("single quoted empty string", rwTestCase{
		in: `name: ''
`,
	}.run)

	t.Run("yaml expansion budget resets per document", func(t *testing.T) {
		reader, err := parsing.Format("yaml").NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}

		makeDoc := func(aliasCount int) string {
			res := "root: &root value\nitems:\n"
			for i := 0; i < aliasCount; i++ {
				res += "  - *root\n"
			}
			return res
		}

		multiDoc := makeDoc(1000) + "---\n" + makeDoc(1000)
		res, err := reader.Read([]byte(multiDoc))
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}

		first, err := res.GetSliceIndex(0)
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		second, err := res.GetSliceIndex(1)
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		for _, doc := range []*model.Value{first, second} {
			items, err := doc.GetMapKey("items")
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			last, err := items.GetSliceIndex(999)
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			got, err := last.StringValue()
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if got != "value" {
				t.Fatalf("unexpected value: %s", got)
			}
		}
	})
}

func TestYamlReader_MergeKeys(t *testing.T) {
	t.Run("merge an alias", rwTestCase{
		in: `foo: &foo
  one: 1
bar:
  <<: *foo
  two: 2
`,
		out: `foo:
    one: 1
bar:
    one: 1
    two: 2
`,
	}.run)

	t.Run("merge an inline map", rwTestCase{
		in: `bar:
  <<: {one: 1}
  two: 2
`,
		out: `bar:
    one: 1
    two: 2
`,
	}.run)

	t.Run("explicit keys take precedence over merged keys", rwTestCase{
		in: `base: &base
  a: 1
  b: 2
before:
  b: 3
  <<: *base
after:
  <<: *base
  b: 3
`,
		out: `base:
    a: 1
    b: 2
before:
    b: 3
    a: 1
after:
    a: 1
    b: 3
`,
	}.run)

	t.Run("earlier maps in a merge sequence take precedence", rwTestCase{
		in: `a: &a {k: 1, x: a}
b: &b {k: 2, y: b}
c:
  <<: [*a, *b]
`,
		out: `a: {k: 1, x: a}
b: {k: 2, y: b}
c:
    k: 1
    x: a
    y: b
`,
	}.run)

	t.Run("merged map containing a merge", rwTestCase{
		in: `a: &a {x: 1}
b: &b
  <<: *a
  y: 2
c:
  <<: *b
  z: 3
`,
		out: `a: {x: 1}
b:
    x: 1
    y: 2
c:
    x: 1
    y: 2
    z: 3
`,
	}.run)

	t.Run("quoted key is not a merge", testCase{
		in: `"<<": {one: 1}
`,
		assert: func(t *testing.T, res *model.Value) {
			keys, err := res.MapKeys()
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if !cmp.Equal([]string{"<<"}, keys) {
				t.Fatalf("unexpected keys: %v", keys)
			}
		},
	}.run)

	t.Run("merged values can be selected", testCase{
		in: `foo: &foo
  one: 1
bar:
  <<: *foo
`,
		assert: func(t *testing.T, res *model.Value) {
			bar, err := res.GetMapKey("bar")
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			keys, err := bar.MapKeys()
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if !cmp.Equal([]string{"one"}, keys) {
				t.Fatalf("unexpected keys: %v", keys)
			}
			one, err := bar.GetMapKey("one")
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			got, err := one.IntValue()
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if got != 1 {
				t.Fatalf("unexpected value: %d", got)
			}
		},
	}.run)

	t.Run("merge value must be a map", func(t *testing.T) {
		r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		for _, in := range []string{
			"a:\n  <<: 1\n",
			"a:\n  <<: [1]\n",
			"s: &s [1]\na:\n  <<: *s\n",
		} {
			_, err := r.Read([]byte(in))
			if !errors.Is(err, yaml.ErrYamlInvalidMergeValue) {
				t.Errorf("expected ErrYamlInvalidMergeValue for %q, got %v", in, err)
			}
		}
	})

	t.Run("a second merge key in a mapping is rejected", func(t *testing.T) {
		r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		in := "a: &a {x: 1}\nb: &b {x: 2, z: 3}\nc:\n  <<: *a\n  <<: *b\n"
		_, err = r.Read([]byte(in))
		if !errors.Is(err, yaml.ErrYamlDuplicateMergeKey) {
			t.Fatalf("expected ErrYamlDuplicateMergeKey, got %v", err)
		}
		if want := "already defined at line 4 (duplicate at line 5)"; !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to contain %q, got %q", want, err)
		}
	})
}

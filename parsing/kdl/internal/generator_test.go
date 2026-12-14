package internal

import (
	"fmt"
	"strings"
	"testing"
)

func TestGenerator_SimpleNode(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{Name: "node"},
		},
	}
	result, err := GenerateString(doc, DefaultGenerateOptions())
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(result) != "node" {
		t.Errorf("expected 'node', got %q", result)
	}
}

func TestGenerator_NodeWithArgs(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{
				Name: "node",
				Arguments: []*Value{
					{Value: "hello"},
					{Value: int64(42)},
					{Value: true},
				},
			},
		},
	}
	result, err := GenerateString(doc, DefaultGenerateOptions())
	if err != nil {
		t.Fatal(err)
	}
	expected := `node "hello" 42 #true`
	if strings.TrimSpace(result) != expected {
		t.Errorf("expected %q, got %q", expected, strings.TrimSpace(result))
	}
}

func TestGenerator_NodeWithProperties(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{
				Name: "node",
				Properties: []*Property{
					{Key: "key", Value: &Value{Value: "value"}},
					{Key: "count", Value: &Value{Value: int64(5)}},
				},
			},
		},
	}
	result, err := GenerateString(doc, DefaultGenerateOptions())
	if err != nil {
		t.Fatal(err)
	}
	expected := `node key="value" count=5`
	if strings.TrimSpace(result) != expected {
		t.Errorf("expected %q, got %q", expected, strings.TrimSpace(result))
	}
}

func TestGenerator_NodeWithChildren(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{
				Name: "parent",
				Children: []*Node{
					{Name: "child1"},
					{Name: "child2"},
				},
			},
		},
	}
	result, err := GenerateString(doc, DefaultGenerateOptions())
	if err != nil {
		t.Fatal(err)
	}
	expected := "parent {\n    child1\n    child2\n}"
	if strings.TrimSpace(result) != expected {
		t.Errorf("expected:\n%s\ngot:\n%s", expected, strings.TrimSpace(result))
	}
}

func TestGenerator_NullValue(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{Name: "node", Arguments: []*Value{{Value: nil}}},
		},
	}
	result, err := GenerateString(doc, DefaultGenerateOptions())
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(result) != "node #null" {
		t.Errorf("expected 'node #null', got %q", strings.TrimSpace(result))
	}
}

func TestGenerator_Float(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{Name: "node", Arguments: []*Value{{Value: float64(3.14)}}},
		},
	}
	result, err := GenerateString(doc, DefaultGenerateOptions())
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(result) != "node 3.14" {
		t.Errorf("expected 'node 3.14', got %q", strings.TrimSpace(result))
	}
}

func TestGenerator_TypeAnnotation(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{
				Name: "node",
				Type: "mytype",
				Arguments: []*Value{
					{Type: "u8", Value: int64(42)},
				},
			},
		},
	}
	result, err := GenerateString(doc, DefaultGenerateOptions())
	if err != nil {
		t.Fatal(err)
	}
	expected := "(mytype)node (u8)42"
	if strings.TrimSpace(result) != expected {
		t.Errorf("expected %q, got %q", expected, strings.TrimSpace(result))
	}
}

func TestGenerator_QuotedNodeName(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{Name: "my node"},
		},
	}
	result, err := GenerateString(doc, DefaultGenerateOptions())
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(result) != `"my node"` {
		t.Errorf("expected quoted name, got %q", strings.TrimSpace(result))
	}
}

// Names that aren't valid bare identifiers in the version written are quoted,
// and every name is read back as it was.
func TestGenerator_IdentifierQuoting(t *testing.T) {
	tests := []struct {
		name   string
		v2, v1 string
	}{
		{name: "node", v2: `node`, v1: `node`},
		{name: "#text", v2: `"#text"`, v1: `"#text"`},
		{name: "a#b", v2: `"a#b"`, v1: `a#b`},
		{name: "r#x", v2: `"r#x"`, v1: `"r#x"`},
		{name: "5a", v2: `"5a"`, v1: `"5a"`},
		{name: "-5", v2: `"-5"`, v1: `"-5"`},
		{name: ".5", v2: `".5"`, v1: `.5`},
		{name: "+.5", v2: `"+.5"`, v1: `+.5`},
		{name: "-.5", v2: `"-.5"`, v1: `-.5`},
		{name: ".a", v2: `.a`, v1: `.a`},
		{name: "a.5", v2: `a.5`, v1: `a.5`},
		{name: "-", v2: `-`, v1: `-`},
		{name: "-a", v2: `-a`, v1: `-a`},
		{name: "true", v2: `"true"`, v1: `"true"`},
		{name: "null", v2: `"null"`, v1: `"null"`},
		{name: "-inf", v2: `"-inf"`, v1: `"-inf"`},
		{name: "nan", v2: `"nan"`, v1: `"nan"`},
		{name: "a\u200eb", v2: `"a\u{200e}b"`, v1: "a\u200eb"},
		{name: "a b", v2: `"a b"`, v1: `"a b"`},
	}
	for _, tc := range tests {
		for _, version := range []Version{Version2, Version1} {
			exp := tc.v2
			if version == Version1 {
				exp = tc.v1
			}
			t.Run(fmt.Sprintf("%q v%d", tc.name, version), func(t *testing.T) {
				opts := DefaultGenerateOptions()
				opts.Version = version
				doc := &Document{Nodes: []*Node{{
					Name:       tc.name,
					Type:       tc.name,
					Properties: []*Property{{Key: tc.name, Value: &Value{Value: int64(1)}}},
				}}}
				got, err := GenerateString(doc, opts)
				if err != nil {
					t.Fatal(err)
				}
				if want := fmt.Sprintf("(%s)%s %s=1\n", exp, exp, exp); got != want {
					t.Errorf("expected %q, got %q", want, got)
				}
				parsed, err := Parse(got)
				if err != nil {
					t.Fatalf("parse %q: %v", got, err)
				}
				if len(parsed.Nodes) != 1 || len(parsed.Nodes[0].Properties) != 1 {
					t.Fatalf("unexpected document read from %q", got)
				}
				n := parsed.Nodes[0]
				if n.Name != tc.name || n.Type != tc.name || n.Properties[0].Key != tc.name {
					t.Errorf("read %q back as name %q, type %q and key %q", got, n.Name, n.Type, n.Properties[0].Key)
				}
			})
		}
	}
}

func TestGenerator_CompactMode(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{
				Name: "parent",
				Children: []*Node{
					{Name: "child", Arguments: []*Value{{Value: int64(1)}}},
				},
			},
		},
	}
	opts := GenerateOptions{Compact: true}
	result, err := GenerateString(doc, opts)
	if err != nil {
		t.Fatal(err)
	}
	expected := "parent{child 1;}"
	if result != expected {
		t.Errorf("expected %q, got %q", expected, result)
	}
}

func TestGenerator_CompactModeNodes(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{Name: "a", Arguments: []*Value{{Value: int64(1)}}},
			{
				Name: "parent",
				Children: []*Node{
					{Name: "child", Arguments: []*Value{{Value: int64(1)}}},
				},
			},
			{Name: "b", Arguments: []*Value{{Value: int64(2)}}},
		},
	}
	result, err := GenerateString(doc, GenerateOptions{Compact: true})
	if err != nil {
		t.Fatal(err)
	}
	expected := "a 1;parent{child 1;};b 2"
	if result != expected {
		t.Errorf("expected %q, got %q", expected, result)
	}
}

func TestGenerator_StringEscaping(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{Name: "node", Arguments: []*Value{{Value: "hello\nworld"}}},
		},
	}
	result, err := GenerateString(doc, DefaultGenerateOptions())
	if err != nil {
		t.Fatal(err)
	}
	expected := `node "hello\nworld"`
	if strings.TrimSpace(result) != expected {
		t.Errorf("expected %q, got %q", expected, strings.TrimSpace(result))
	}
}

func TestGenerator_StringUnicodeEscaping(t *testing.T) {
	tests := []struct {
		in, out string
	}{
		{in: "caf\u00e9", out: "\"caf\u00e9\""},
		{in: "a\x01b", out: `"a\u{1}b"`},
		{in: "a\x7fb", out: `"a\u{7f}b"`},
		{in: "a\vb", out: `"a\u{b}b"`},
		{in: "a\u0085b", out: `"a\u{85}b"`},
		{in: "a\u200eb", out: `"a\u{200e}b"`},
		{in: "a\u202eb", out: `"a\u{202e}b"`},
		{in: "a\u2066b", out: `"a\u{2066}b"`},
		{in: "a\u2028b\u2029c", out: `"a\u{2028}b\u{2029}c"`},
		{in: "\ufeffa", out: `"\u{feff}a"`},
	}
	for _, tc := range tests {
		for _, version := range []Version{Version2, Version1} {
			t.Run(fmt.Sprintf("%q v%d", tc.in, version), func(t *testing.T) {
				opts := DefaultGenerateOptions()
				opts.Version = version
				doc := &Document{Nodes: []*Node{{Name: "node", Arguments: []*Value{{Value: tc.in}}}}}
				got, err := GenerateString(doc, opts)
				if err != nil {
					t.Fatal(err)
				}
				if want := "node " + tc.out + "\n"; got != want {
					t.Errorf("expected %q, got %q", want, got)
				}
				parsed, err := Parse(got)
				if err != nil {
					t.Fatalf("parse %q: %v", got, err)
				}
				if len(parsed.Nodes) != 1 || len(parsed.Nodes[0].Arguments) != 1 || parsed.Nodes[0].Arguments[0].Value != tc.in {
					t.Errorf("unexpected document read from %q", got)
				}
			})
		}
	}
}

func TestGenerator_RoundTrip(t *testing.T) {
	inputs := []string{
		`node "hello" 42`,
		"parent {\n    child 1\n}",
		`node key="value"`,
		`node #true #false #null`,
	}

	for _, input := range inputs {
		doc, err := Parse(input)
		if err != nil {
			t.Fatalf("parse %q: %v", input, err)
		}
		result, err := GenerateString(doc, DefaultGenerateOptions())
		if err != nil {
			t.Fatalf("generate %q: %v", input, err)
		}

		// Re-parse to verify
		doc2, err := Parse(result)
		if err != nil {
			t.Fatalf("re-parse %q: %v", result, err)
		}

		if len(doc.Nodes) != len(doc2.Nodes) {
			t.Errorf("round-trip %q: node count mismatch: %d vs %d", input, len(doc.Nodes), len(doc2.Nodes))
		}
	}
}

func TestGenerator_BoolFalse(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{Name: "node", Arguments: []*Value{{Value: false}}},
		},
	}
	result, err := GenerateString(doc, DefaultGenerateOptions())
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(result) != "node #false" {
		t.Errorf("expected 'node #false', got %q", strings.TrimSpace(result))
	}
}

func TestGenerator_V1Output(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{
				Name: "node",
				Arguments: []*Value{
					{Value: true},
					{Value: false},
					{Value: nil},
				},
			},
		},
	}
	opts := DefaultGenerateOptions()
	opts.Version = Version1
	result, err := GenerateString(doc, opts)
	if err != nil {
		t.Fatal(err)
	}
	expected := "node true false null"
	if strings.TrimSpace(result) != expected {
		t.Errorf("expected %q, got %q", expected, strings.TrimSpace(result))
	}
}

func TestGenerator_V2Output(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{
				Name: "node",
				Arguments: []*Value{
					{Value: true},
					{Value: false},
					{Value: nil},
				},
			},
		},
	}
	opts := DefaultGenerateOptions()
	opts.Version = Version2
	result, err := GenerateString(doc, opts)
	if err != nil {
		t.Fatal(err)
	}
	expected := "node #true #false #null"
	if strings.TrimSpace(result) != expected {
		t.Errorf("expected %q, got %q", expected, strings.TrimSpace(result))
	}
}

func TestGenerator_V1DefaultsToV2(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{Name: "node", Arguments: []*Value{{Value: true}}},
		},
	}
	// Zero-value Version should default to v2
	opts := GenerateOptions{Indent: "    "}
	result, err := GenerateString(doc, opts)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(result) != "node #true" {
		t.Errorf("expected v2 output by default, got %q", strings.TrimSpace(result))
	}
}

func TestGenerator_V1Properties(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{
				Name: "node",
				Properties: []*Property{
					{Key: "active", Value: &Value{Value: true}},
					{Key: "empty", Value: &Value{Value: nil}},
				},
			},
		},
	}
	opts := DefaultGenerateOptions()
	opts.Version = Version1
	result, err := GenerateString(doc, opts)
	if err != nil {
		t.Fatal(err)
	}
	expected := "node active=true empty=null"
	if strings.TrimSpace(result) != expected {
		t.Errorf("expected %q, got %q", expected, strings.TrimSpace(result))
	}
}

func TestGenerator_V1Children(t *testing.T) {
	doc := &Document{
		Nodes: []*Node{
			{
				Name: "parent",
				Children: []*Node{
					{Name: "enabled", Arguments: []*Value{{Value: true}}},
					{Name: "data", Arguments: []*Value{{Value: nil}}},
				},
			},
		},
	}
	opts := DefaultGenerateOptions()
	opts.Version = Version1
	result, err := GenerateString(doc, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result, "enabled true") {
		t.Errorf("expected v1 'enabled true' in output, got:\n%s", result)
	}
	if !strings.Contains(result, "data null") {
		t.Errorf("expected v1 'data null' in output, got:\n%s", result)
	}
}

func TestGenerator_V1RoundTrip(t *testing.T) {
	// Parse v1 input, generate as v1, re-parse — should match
	input := "node true false null"
	doc, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	opts := DefaultGenerateOptions()
	opts.Version = Version1
	output, err := GenerateString(doc, opts)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(output) != input {
		t.Errorf("expected %q, got %q", input, strings.TrimSpace(output))
	}
}

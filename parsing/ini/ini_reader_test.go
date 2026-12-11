package ini_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/ini"
)

func readINI(t *testing.T, doc string) *model.Value {
	t.Helper()
	r, err := ini.INI.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.Read([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// getPath walks map keys from v.
func getPath(t *testing.T, v *model.Value, path ...string) *model.Value {
	t.Helper()
	for _, p := range path {
		var err error
		v, err = v.GetMapKey(p)
		if err != nil {
			t.Fatalf("getting %q: %v", strings.Join(path, " > "), err)
		}
	}
	return v
}

func assertKeys(t *testing.T, v *model.Value, path []string, want ...string) {
	t.Helper()
	got, err := getPath(t, v, path...).MapKeys()
	if err != nil {
		t.Fatal(err)
	}
	if len(want) == 0 && len(got) == 0 {
		return
	}
	if !cmp.Equal(want, got) {
		t.Errorf("keys at %q: %s", strings.Join(path, " > "), cmp.Diff(want, got))
	}
}

func TestIniReader_ChildSections(t *testing.T) {
	// ChildSections returns every descendant, not just direct children, so
	// recursing over it nested [a.a.a] under both [a] and [a.a], and the work
	// doubled with each level of nesting (GHSA-c539-8594-85c8).
	t.Run("descendants are nested once, under their parent", func(t *testing.T) {
		v := readINI(t, "[a]\nk=1\n[a.a]\nk=2\n[a.a.a]\nk=3\n")

		assertKeys(t, v, nil, "a", "a.a", "a.a.a")
		assertKeys(t, v, []string{"a"}, "k", "a.a")
		assertKeys(t, v, []string{"a", "a.a"}, "k", "a.a.a")
		assertKeys(t, v, []string{"a", "a.a", "a.a.a"}, "k")
		assertKeys(t, v, []string{"a.a"}, "k", "a.a.a")
		assertKeys(t, v, []string{"a.a.a"}, "k")

		got, err := getPath(t, v, "a", "a.a", "a.a.a", "k").StringValue()
		if err != nil {
			t.Fatal(err)
		}
		if got != "3" {
			t.Errorf("expected 3, got %q", got)
		}
	})

	t.Run("nested copies are independent values", func(t *testing.T) {
		v := readINI(t, "[a]\n[a.b]\nk=1\n")
		if err := getPath(t, v, "a", "a.b").SetMapKey("k", model.NewStringValue("changed")); err != nil {
			t.Fatal(err)
		}
		got, err := getPath(t, v, "a.b", "k").StringValue()
		if err != nil {
			t.Fatal(err)
		}
		if got != "1" {
			t.Errorf("changing the nested copy changed the top level copy to %q", got)
		}
	})

	t.Run("a section with no direct parent nests under its nearest ancestor", func(t *testing.T) {
		v := readINI(t, "[a]\nk=1\n[a.b.c]\nk=2\n")
		assertKeys(t, v, []string{"a"}, "k", "a.b.c")
	})

	t.Run("children keep file order", func(t *testing.T) {
		v := readINI(t, "[p]\n[p.z]\n[p.a]\n[p.m]\n")
		assertKeys(t, v, []string{"p"}, "p.z", "p.a", "p.m")
	})

	t.Run("sections that only share a name prefix are not nested", func(t *testing.T) {
		v := readINI(t, "[a]\n[ab]\n[a-b]\n[a.b]\n")
		assertKeys(t, v, []string{"a"}, "a.b")
		assertKeys(t, v, []string{"ab"})
		assertKeys(t, v, []string{"a-b"})
	})

	// Without the fix this needs around 2^1000 steps and never finishes. With it
	// the work is proportional to the input (about 1MB here).
	t.Run("deep nesting is read in linear time", func(t *testing.T) {
		const depth = 1_000
		var b strings.Builder
		name := ""
		for i := 0; i < depth; i++ {
			if i > 0 {
				name += "."
			}
			name += "a"
			fmt.Fprintf(&b, "[%s]\nk=%d\n", name, i)
		}

		v := readINI(t, b.String())

		n, err := v.MapLen()
		if err != nil {
			t.Fatal(err)
		}
		if n != depth {
			t.Fatalf("expected %d top level sections, got %d", depth, n)
		}

		// Follow the chain all the way down from the first section.
		cur := getPath(t, v, "a")
		name = "a"
		for i := 1; i < depth; i++ {
			name += ".a"
			keys, err := cur.MapKeys()
			if err != nil {
				t.Fatal(err)
			}
			if !cmp.Equal([]string{"k", name}, keys) {
				t.Fatalf("level %d: unexpected keys %v", i, keys)
			}
			cur = getPath(t, cur, name)
		}
	})
}

// gopkg.in/ini.v1 before v1.68.0 cut a quoted value at the first comment
// marker inside the quotes, so `a = "x ; y"` was read as `"x`.
func TestIniReader_CommentMarkersInsideQuotes(t *testing.T) {
	v := readINI(t, "a = \"x ; y\"\nb = \"x # y\"\nc = 'x ; y'\nd = x ; comment\n")

	want := map[string]string{
		"a": "x ; y",
		"b": "x # y",
		"c": "x ; y",
		"d": "x",
	}
	for key, wantVal := range want {
		got, err := getPath(t, v, key).StringValue()
		if err != nil {
			t.Fatal(err)
		}
		if got != wantVal {
			t.Errorf("%s = %q, want %q", key, got, wantVal)
		}
	}
}

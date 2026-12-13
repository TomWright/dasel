package execution_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/tomwright/dasel/v3/execution"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/model/orderedmap"
	"github.com/tomwright/dasel/v3/parsing"
	_ "github.com/tomwright/dasel/v3/parsing/json"
)

// delJSONTest reads the input as JSON, runs the selector and compares both the
// selector result and the (modified) input against the expected JSON.
type delJSONTest struct {
	in   string
	s    string
	out  string
	root string
	opts []execution.ExecuteOptionFn
}

func (tc delJSONTest) run(t *testing.T) {
	t.Helper()
	r, err := parsing.Format("json").NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	w, err := parsing.Format("json").NewWriter(parsing.WriterOptions{Compact: true})
	if err != nil {
		t.Fatal(err)
	}
	in, err := r.Read([]byte(tc.in))
	if err != nil {
		t.Fatal(err)
	}
	// $root is the document, as when run from the command line.
	opts := append([]execution.ExecuteOptionFn{execution.WithVariable("root", in)}, tc.opts...)
	res, err := execution.ExecuteSelector(context.Background(), tc.s, in, execution.NewOptions(opts...))
	if err != nil {
		t.Fatal(err)
	}
	write := func(v *model.Value) string {
		b, err := w.Write(v)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	if tc.out != "" {
		if got := write(res); got != tc.out {
			t.Errorf("unexpected result:\nexp: %s\ngot: %s", tc.out, got)
		}
	}
	if tc.root != "" {
		if got := write(in); got != tc.root {
			t.Errorf("unexpected root:\nexp: %s\ngot: %s", tc.root, got)
		}
	}
}

func TestFuncDel(t *testing.T) {
	t.Run("map key", delJSONTest{
		in:   `{"a":1,"b":2}`,
		s:    `del(a)`,
		out:  `{"b":2}`,
		root: `{"b":2}`,
	}.run)
	t.Run("several keys", delJSONTest{
		in:   `{"a":1,"b":2,"c":3}`,
		s:    `del(a, c)`,
		root: `{"b":2}`,
	}.run)
	t.Run("nested key", delJSONTest{
		in:   `{"a":{"b":1,"c":2}}`,
		s:    `del(a.b)`,
		root: `{"a":{"c":2}}`,
	}.run)
	t.Run("key and its child", delJSONTest{
		in:   `{"a":{"b":1},"c":2}`,
		s:    `del(a.b, a)`,
		root: `{"c":2}`,
	}.run)
	t.Run("slice index", delJSONTest{
		in:   `{"a":[1,2,3]}`,
		s:    `del(a[1])`,
		root: `{"a":[1,3]}`,
	}.run)
	t.Run("several slice indexes", delJSONTest{
		in:   `{"a":[1,2,3,4]}`,
		s:    `del(a[0], a[2])`,
		root: `{"a":[2,4]}`,
	}.run)
	t.Run("same slice index twice", delJSONTest{
		in:   `{"a":[1,2,3]}`,
		s:    `del(a[0], a[0])`,
		root: `{"a":[2,3]}`,
	}.run)
	t.Run("nested slices", delJSONTest{
		in:   `[[1,2,3],[4,5]]`,
		s:    `del($this[0][1], $this[1])`,
		root: `[[1,3]]`,
	}.run)
	t.Run("map in slice", delJSONTest{
		in:   `{"users":[{"name":"a","password":"x"},{"name":"b","password":"y"}]}`,
		s:    `del(users[0].password)`,
		root: `{"users":[{"name":"a"},{"name":"b","password":"y"}]}`,
	}.run)
	t.Run("recursive descent", delJSONTest{
		in:   `{"users":[{"name":"a","password":"y"},{"name":"b"}],"nested":{"deep":{"password":"z"}}}`,
		s:    `del(..password)`,
		root: `{"users":[{"name":"a"},{"name":"b"}],"nested":{"deep":{}}}`,
	}.run)
	t.Run("recursive descent with no matches", delJSONTest{
		in:   `{"a":1}`,
		s:    `del(..password)`,
		root: `{"a":1}`,
	}.run)
	t.Run("filter", delJSONTest{
		in:   `{"a":[1,5,2,6,3]}`,
		s:    `del(a.filter($this > 3))`,
		root: `{"a":[1,2,3]}`,
	}.run)
	t.Run("spread filter", delJSONTest{
		in:   `{"a":[1,5,2,6,3]}`,
		s:    `del(a.filter($this > 3)...)`,
		root: `{"a":[1,2,3]}`,
	}.run)
	t.Run("whole slice", delJSONTest{
		in:   `{"a":[1,2],"b":3}`,
		s:    `del(a)`,
		root: `{"b":3}`,
	}.run)
	t.Run("spread map values", delJSONTest{
		in:   `{"a":{"x":1,"y":2},"b":3}`,
		s:    `del(a...)`,
		root: `{"a":{},"b":3}`,
	}.run)
	t.Run("search", delJSONTest{
		in:   `{"a":{"x":1,"y":2},"b":{"x":3}}`,
		s:    `del(search($key == "x"))`,
		root: `{"a":{"y":2},"b":{}}`,
	}.run)
	t.Run("chained returns the value it was called on", delJSONTest{
		in:   `{"a":{"b":1,"c":2},"d":3}`,
		s:    `a.del(b)`,
		out:  `{"c":2}`,
		root: `{"a":{"c":2},"d":3}`,
	}.run)
	t.Run("each", delJSONTest{
		in:   `{"users":[{"name":"a","password":"x"},{"name":"b","password":"y"}]}`,
		s:    `users.each(del(password))`,
		root: `{"users":[{"name":"a"},{"name":"b"}]}`,
	}.run)
	t.Run("in a branch", delJSONTest{
		in:   `{"a":{"x":1,"y":2},"b":{"x":3,"y":4}}`,
		s:    `branch(a, b).del(x)`,
		root: `{"a":{"y":2},"b":{"y":4}}`,
		opts: []execution.ExecuteOptionFn{execution.WithUnstable()},
	}.run)

	t.Run("indexes in descending order", delJSONTest{
		in:   `{"a":[0,1,2,3]}`,
		s:    `del(a[3], a[0])`,
		root: `{"a":[1,2]}`,
	}.run)
	t.Run("index and filter selecting the same item", delJSONTest{
		in:   `{"a":[0,1,2,3]}`,
		s:    `del(a[1], a.filter($this == 1))`,
		root: `{"a":[0,2,3]}`,
	}.run)
	t.Run("range", delJSONTest{
		in:   `{"a":[0,1,2,3]}`,
		s:    `del(a[1:3])`,
		root: `{"a":[0]}`,
	}.run)
	t.Run("chained del calls", delJSONTest{
		in:   `{"a":1,"b":2,"c":3}`,
		s:    `del(a).del(b)`,
		root: `{"c":3}`,
	}.run)
	t.Run("in map", delJSONTest{
		in:   `{"a":[{"x":1,"y":2},{"x":3}]}`,
		s:    `a.map(del(x))`,
		out:  `[{"y":2},{}]`,
		root: `{"a":[{"y":2},{}]}`,
	}.run)
	t.Run("no arguments", delJSONTest{
		in:   `{"a":[1,2]}`,
		s:    `del()`,
		root: `{"a":[1,2]}`,
	}.run)
	t.Run("spread of an empty slice", delJSONTest{
		in:   `{"a":[]}`,
		s:    `del(a...)`,
		root: `{"a":[]}`,
	}.run)
	t.Run("filter with no matches", delJSONTest{
		in:   `{"a":[1,2]}`,
		s:    `del(a.filter($this > 5))`,
		root: `{"a":[1,2]}`,
	}.run)
	t.Run("spread of a filter with no matches", delJSONTest{
		in:   `{"a":[1,2]}`,
		s:    `del(a.filter($this > 5)...)`,
		root: `{"a":[1,2]}`,
	}.run)
	t.Run("spread of a list holding a search with no matches", delJSONTest{
		in:   `{"u":[{"name":"a","password":"x"}],"n":1}`,
		s:    `del([..password, ..secret]...)`,
		root: `{"u":[{"name":"a"}],"n":1}`,
	}.run)
	// Assignments and object literals can leave the same value in more than
	// one entry. Only the entry it was selected from is deleted.
	t.Run("renaming a key", delJSONTest{
		in:  `{"a":"s","c":1}`,
		s:   `{$this..., b: a}.del(a)`,
		out: `{"c":1,"b":"s"}`,
	}.run)
	t.Run("value assigned to another key, deleting the copy", delJSONTest{
		in:   `{"a":1,"b":0}`,
		s:    `$this.b = a; $root.del($root.b)`,
		root: `{"a":1}`,
	}.run)
	t.Run("value assigned to another key, deleting the original", delJSONTest{
		in:   `{"a":1,"b":0}`,
		s:    `$this.b = a; $root.del($root.a)`,
		root: `{"b":1}`,
	}.run)
	t.Run("value assigned to another key, deleting both", delJSONTest{
		in:   `{"a":1,"b":0}`,
		s:    `$this.b = a; $root.del($root.a, $root.b)`,
		root: `{}`,
	}.run)
	t.Run("value assigned to another key, then read from both", delJSONTest{
		in:   `{"x":{"k":1},"y":{"k":2},"z":1}`,
		s:    `$this.x = y; $root.del($root.x, $root.y.k)`,
		root: `{"y":{},"z":1}`,
	}.run)
	t.Run("value assigned to another key, then read from both in reverse", delJSONTest{
		in:   `{"x":{"k":1},"y":{"k":2},"z":1}`,
		s:    `$this.x = y; $root.del($root.y, $root.x.k)`,
		root: `{"x":{},"z":1}`,
	}.run)
	t.Run("value assigned to another key, deleting it and the list holding it", delJSONTest{
		in:   `{"l":[{"k":1},2],"z":0}`,
		s:    `$this.z = l[0]; $root.del($root.l, $root.l[0])`,
		root: `{"z":{"k":1}}`,
	}.run)
	t.Run("value assigned to another key, deleting the same entry twice", delJSONTest{
		in:   `{"l":[{"k":1},2],"z":0}`,
		s:    `$this.z = l[0]; $root.del($root.l[0], $root.l[0])`,
		root: `{"l":[2],"z":{"k":1}}`,
	}.run)
	t.Run("value assigned to another index, deleting both by filter", delJSONTest{
		in:   `{"l":[{"k":1},{"k":2},3]}`,
		s:    `$this.l[1] = l[0]; $root.del($root.l.filter(typeOf($this) == "map"))`,
		root: `{"l":[3]}`,
	}.run)
	t.Run("value assigned to another key, deleting both by spread", delJSONTest{
		in:   `{"m":{"x":{"k":1},"y":0},"z":1}`,
		s:    `$this.m.y = m.x; $root.del($root.m...)`,
		root: `{"m":{},"z":1}`,
	}.run)
	t.Run("filtered copy kept while deleting the originals by spread", delJSONTest{
		in:   `{"keep":0,"users":[{"name":"a","admin":true},{"name":"b","admin":false}]}`,
		s:    `$this.keep = users.filter(admin); $root.del($root.users...)`,
		root: `{"keep":[{"name":"a","admin":true}],"users":[]}`,
	}.run)
	t.Run("filtered copy kept while deleting the originals by filter", delJSONTest{
		in:   `{"keep":0,"users":[{"name":"a","admin":true},{"name":"b","admin":false}]}`,
		s:    `$this.keep = users.filter(admin); $root.del($root.users.filter(admin))`,
		root: `{"keep":[{"name":"a","admin":true}],"users":[{"name":"b","admin":false}]}`,
	}.run)
	t.Run("value held by a third key, deleting the others by spread", delJSONTest{
		in:   `{"m":{"x":{"k":1},"y":0},"z":0}`,
		s:    `$root.m.y = $root.m.x; $root.z = $root.m.x; $root.del($root.m...)`,
		root: `{"m":{},"z":{"k":1}}`,
	}.run)
	t.Run("value held by a third key read earlier, deleting the others by spread", delJSONTest{
		in:   `{"m":{"x":{"k":1},"y":0},"z":0}`,
		s:    `$root.m.y = $root.m.x; $root.z = $root.m.x; $root.z.k; $root.del($root.m...)`,
		root: `{"m":{},"z":{"k":1}}`,
	}.run)
	t.Run("value assigned to another key, read by the filter selecting it", delJSONTest{
		in:   `{"owner":0,"users":[{"name":"a"},{"name":"b"}]}`,
		s:    `$this.owner = users[0]; $root.del($root.users.filter(name == $root.owner.name))`,
		root: `{"owner":{"name":"a"},"users":[{"name":"b"}]}`,
	}.run)
	t.Run("value assigned to another key, selected through it", delJSONTest{
		in:   `{"owner":0,"users":[{"name":"a"},{"name":"b"}]}`,
		s:    `$this.owner = users[0]; $root.del($root.users.filter(name == "a"), $root.owner.name)`,
		root: `{"owner":{},"users":[{"name":"b"}]}`,
	}.run)
	t.Run("variable holding a list", delJSONTest{
		in:   `{"a":[1,2],"b":1}`,
		s:    `$v = $root.a; $root.del($v)`,
		root: `{"b":1}`,
	}.run)
	t.Run("variable holding a map", delJSONTest{
		in:   `{"a":{"x":1},"b":1}`,
		s:    `$v = $root.a; $root.del($v)`,
		root: `{"b":1}`,
	}.run)
	t.Run("variable holding a child of a map held by two keys", delJSONTest{
		in:   `{"x":{"k":{"a":1},"j":1},"y":0}`,
		s:    `$root.y = $root.x; $v = $root.x.k; $root.del($v)`,
		root: `{"x":{"j":1},"y":{"j":1}}`,
	}.run)
	t.Run("list held by two keys, deleting items through each", delJSONTest{
		in:   `{"x":[1,2,3],"y":0}`,
		s:    `$root.y = $root.x; $root.del($root.x[0], $root.y[2])`,
		root: `{"x":[2],"y":[2]}`,
	}.run)
	t.Run("variable holding one of several equal items", delJSONTest{
		in:   `{"l":[{"k":1},{"k":1},{"k":1}]}`,
		s:    `$v = $root.l[1]; $root.del($v)`,
		root: `{"l":[{"k":1},{"k":1}]}`,
	}.run)
	t.Run("one of several equal items", delJSONTest{
		in:   `{"l":[1,1,1]}`,
		s:    `del(l[1], l[2])`,
		root: `{"l":[1]}`,
	}.run)
	t.Run("search with no matches", delJSONTest{
		in:   `{"a":1}`,
		s:    `del(search($key == "nope"))`,
		root: `{"a":1}`,
	}.run)
	t.Run("recursive descent with no matches", delJSONTest{
		in:   `{"a":{"b":1}}`,
		s:    `del(..nope)`,
		root: `{"a":{"b":1}}`,
	}.run)
	t.Run("empty list held by the value", delJSONTest{
		in:   `{"l":[[],1]}`,
		s:    `del(l[0])`,
		root: `{"l":[1]}`,
	}.run)
	t.Run("this still the data after the arguments", delJSONTest{
		in:  `{"a":{"x":1},"b":2}`,
		s:   `del(a.x).b`,
		out: `2`,
	}.run)
	t.Run("filtered copy kept while deleting the originals by spread filter", delJSONTest{
		in:   `{"keep":0,"users":[{"name":"a","admin":true},{"name":"b","admin":false}]}`,
		s:    `$this.keep = users.filter(admin); $root.del($root.users.filter(admin)...)`,
		root: `{"keep":[{"name":"a","admin":true}],"users":[{"name":"b","admin":false}]}`,
	}.run)
	t.Run("filtered copy kept while deleting the originals by filter of a filter", delJSONTest{
		in:   `{"keep":0,"users":[{"name":"a","admin":true},{"name":"b","admin":false}]}`,
		s:    `$this.keep = users.filter(admin); $root.del($root.users.filter(admin).filter(true))`,
		root: `{"keep":[{"name":"a","admin":true}],"users":[{"name":"b","admin":false}]}`,
	}.run)
	t.Run("copy kept while deleting the original by index of a range", delJSONTest{
		in:   `{"keep":0,"users":[{"name":"a"},{"name":"b"}]}`,
		s:    `$this.keep = users[0]; $root.del($root.users[0:1][0])`,
		root: `{"keep":{"name":"a"},"users":[{"name":"b"}]}`,
	}.run)
	t.Run("while ranging over the same map", delJSONTest{
		in:   `{"a":1,"b":2,"c":3}`,
		s:    `$root.mapValues($root.del($root.search($key == "a")))`,
		out:  `{"a":{"b":2,"c":3},"b":{"b":2,"c":3},"c":{"b":2,"c":3}}`,
		root: `{"b":2,"c":3}`,
	}.run)
	t.Run("native ordered map", testCase{
		inFn: func() *model.Value {
			return model.NewValue(orderedmap.NewMap().
				Set("a", int64(1)).
				Set("b", []any{int64(1), int64(2), int64(3)}).
				Set("c", orderedmap.NewMap().Set("d", "e").Set("f", "g")))
		},
		s: `del(a, b[0], b[2], c.d)`,
		outFn: func() *model.Value {
			return model.NewValue(orderedmap.NewMap().
				Set("b", []any{int64(2)}).
				Set("c", orderedmap.NewMap().Set("f", "g")))
		},
		compareRoot: true,
	}.run)
	t.Run("native go map", testCase{
		inFn: func() *model.Value {
			return model.NewValue(map[string]any{"a": int64(1), "b": int64(2)})
		},
		s: `del(a)`,
		outFn: func() *model.Value {
			return model.NewValue(map[string]any{"b": int64(2)})
		},
		compareRoot: true,
	}.run)
	t.Run("native slice and its key", testCase{
		inFn: func() *model.Value {
			return model.NewValue(orderedmap.NewMap().Set("a", int64(1)).Set("b", []any{int64(1), int64(2), int64(3)}))
		},
		s: `del(b, b[0])`,
		outFn: func() *model.Value {
			return model.NewValue(orderedmap.NewMap().Set("a", int64(1)))
		},
		compareRoot: true,
	}.run)
	t.Run("native go map holding a slice", testCase{
		inFn: func() *model.Value {
			return model.NewValue(map[string]any{"a": []any{int64(1), int64(2), int64(3)}})
		},
		s: `del(a[1])`,
		outFn: func() *model.Value {
			return model.NewValue(map[string]any{"a": []any{int64(1), int64(3)}})
		},
		compareRoot: true,
	}.run)
	t.Run("native nested slices", testCase{
		inFn: func() *model.Value {
			return model.NewValue([]any{[]any{int64(1), int64(2), int64(3)}, int64(4)})
		},
		s: `del($this[0][1], $this[0][0], $this[1])`,
		outFn: func() *model.Value {
			return model.NewValue([]any{[]any{int64(3)}})
		},
		compareRoot: true,
	}.run)
	t.Run("native spread filter", testCase{
		inFn: func() *model.Value {
			return model.NewValue(orderedmap.NewMap().Set("b", []any{int64(1), int64(2), int64(3)}))
		},
		s: `del(b.filter($this > 1)...)`,
		outFn: func() *model.Value {
			return model.NewValue(orderedmap.NewMap().Set("b", []any{int64(1)}))
		},
		compareRoot: true,
	}.run)
	t.Run("native index of a range", testCase{
		inFn: func() *model.Value {
			return model.NewValue(orderedmap.NewMap().Set("b", []any{int64(1), int64(2), int64(3)}))
		},
		s: `del(b[1:2][0])`,
		outFn: func() *model.Value {
			return model.NewValue(orderedmap.NewMap().Set("b", []any{int64(1), int64(3)}))
		},
		compareRoot: true,
	}.run)
	t.Run("native filter of a filter", testCase{
		inFn: func() *model.Value {
			return model.NewValue(orderedmap.NewMap().Set("b", []any{int64(1), int64(2), int64(3)}))
		},
		s: `del(b.filter($this > 1).filter($this > 2))`,
		outFn: func() *model.Value {
			return model.NewValue(orderedmap.NewMap().Set("b", []any{int64(1), int64(2)}))
		},
		compareRoot: true,
	}.run)
	t.Run("native first of a sort", testCase{
		inFn: func() *model.Value {
			return model.NewValue(orderedmap.NewMap().Set("b", []any{int64(3), int64(1), int64(2)}))
		},
		s: `del(b.sortBy($this).first())`,
		outFn: func() *model.Value {
			return model.NewValue(orderedmap.NewMap().Set("b", []any{int64(3), int64(2)}))
		},
		compareRoot: true,
	}.run)
	t.Run("native slice called on", nativeDelTest{
		in:   map[string]any{"b": []any{1, 2, 3}},
		s:    `b.del($this[0])`,
		out:  []any{int64(2), int64(3)},
		root: map[string]any{"b": []any{2, 3}},
	}.run)
	t.Run("native slice called on twice", nativeDelTest{
		in:   map[string]any{"b": []any{1, 2, 3}},
		s:    `b.del($this[0]).del($this[0])`,
		out:  []any{int64(3)},
		root: map[string]any{"b": []any{3}},
	}.run)
	t.Run("native slice called on, selected from the root", nativeDelTest{
		in:   map[string]any{"b": []any{1, 2, 3}},
		s:    `b.del($root.b[0])`,
		out:  []any{int64(2), int64(3)},
		root: map[string]any{"b": []any{2, 3}},
	}.run)
	t.Run("native typed map holding a slice", nativeDelTest{
		in:   map[string][]int{"a": {1, 2, 3}},
		s:    `del(a[1])`,
		root: map[string][]int{"a": {1, 3}},
	}.run)
	t.Run("native map key twice", nativeDelTest{
		in:   map[string]any{"a": 1, "b": 2},
		s:    `del(a, a)`,
		root: map[string]any{"b": 2},
	}.run)
	t.Run("native map keyed by ints elsewhere", nativeDelTest{
		in:   map[string]any{"a": 1, "b": map[int]any{1: "x"}},
		s:    `del(a)`,
		root: map[string]any{"b": map[int]any{1: "x"}},
	}.run)
	t.Run("native map keyed by ints, deleting a variable", nativeDelTest{
		in:   map[string]any{"a": map[string]any{"x": 1}, "b": map[int]any{1: "x"}, "c": map[any]any{"k": "x"}},
		s:    `$v = $root.a; $root.del($v)`,
		root: map[string]any{"b": map[int]any{1: "x"}, "c": map[any]any{"k": "x"}},
	}.run)
}

// nativeDelTest runs the selector on native Go data, with $root set to it,
// and compares the result and the data against the expected Go values.
type nativeDelTest struct {
	in   any
	s    string
	out  any
	root any
}

func (tc nativeDelTest) run(t *testing.T) {
	t.Helper()
	in := model.NewValue(tc.in)
	res, err := execution.ExecuteSelector(context.Background(), tc.s, in, execution.NewOptions(execution.WithVariable("root", in)))
	if err != nil {
		t.Fatal(err)
	}
	if tc.out != nil {
		got, err := res.GoValue()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, tc.out) {
			t.Errorf("unexpected result:\nexp: %v\ngot: %v", tc.out, got)
		}
	}
	// Maps are changed in place, so the data given is the data changed.
	if !reflect.DeepEqual(tc.in, tc.root) {
		t.Errorf("unexpected root:\nexp: %v\ngot: %v", tc.root, tc.in)
	}
}

func TestFuncDel_Errors(t *testing.T) {
	run := func(in *model.Value, s string, check func(error) bool) func(*testing.T) {
		return func(t *testing.T) {
			_, err := execution.ExecuteSelector(context.Background(), s, in, execution.NewOptions(execution.WithVariable("root", in)))
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !check(err) {
				t.Errorf("unexpected error: %v", err)
			}
		}
	}
	in := func() *model.Value {
		return model.NewValue(orderedmap.NewMap().Set("a", []any{int64(1), int64(2)}))
	}

	t.Run("self", run(in(), `del($this)`, func(err error) bool {
		return errors.Is(err, model.ErrDeleteSelf)
	}))
	t.Run("value not in the data", run(in(), `del({"x": 1}.x)`, func(err error) bool {
		return errors.As(err, &model.ErrDeleteTargetNotFound{})
	}))
	t.Run("literal", run(in(), `del(1)`, func(err error) bool {
		return errors.As(err, &model.ErrDeleteTargetNotFound{})
	}))
	t.Run("literal slice", run(in(), `del([1, 2])`, func(err error) bool {
		return errors.As(err, &model.ErrDeleteTargetNotFound{})
	}))
	t.Run("variable holds a copy", run(in(), `$v = a[0]; $root.del($v)`, func(err error) bool {
		return errors.As(err, &model.ErrDeleteTargetNotFound{})
	}))
	t.Run("root", run(
		model.NewValue(orderedmap.NewMap().Set("a", orderedmap.NewMap().Set("x", int64(1)))),
		`a.del($root)`,
		func(err error) bool {
			return errors.As(err, &model.ErrDeleteTargetNotFound{})
		},
	))
	t.Run("index out of range", run(in(), `del(a[5])`, func(err error) bool {
		return errors.As(err, &model.SliceIndexOutOfRange{})
	}))
	t.Run("native slice called on, deleting itself", run(
		model.NewValue(map[string]any{"a": []any{1, 2}}),
		`a.del($root.a)`,
		func(err error) bool {
			return errors.Is(err, model.ErrDeleteSelf)
		},
	))
	t.Run("empty list read by index outside the value called on", run(
		model.NewValue(orderedmap.NewMap().Set("a", orderedmap.NewMap().Set("x", int64(1))).Set("l", []any{[]any{}})),
		`a.del($root.l[0])`,
		func(err error) bool {
			return errors.As(err, &model.ErrDeleteTargetNotFound{})
		},
	))
	t.Run("value replaced after being assigned to a variable", run(
		model.NewValue(orderedmap.NewMap().Set("a", int64(1))),
		`$v = $root.a; $root.a = 2; $root.del($v)`,
		func(err error) bool {
			return errors.As(err, &model.ErrDeleteTargetNotFound{})
		},
	))
	ambiguous := func(err error) bool {
		return errors.As(err, &model.ErrDeleteAmbiguous{})
	}
	t.Run("variable holding a value held by two keys", run(
		jsonValue(t, `{"owner":0,"users":[{"name":"a"},{"name":"b"}]}`),
		`$root.owner = $root.users[0]; $v = $root.users[0]; $root.owner.name; $root.del($v)`,
		ambiguous,
	))
	t.Run("variable holding a filter of values held by three keys", run(
		jsonValue(t, `{"l":[{"k":1},{"k":2},3],"z":0}`),
		`$root.l[1] = $root.l[0]; $root.z = $root.l[0]; $v = $root.l.filter(typeOf($this) == "map"); $root.del($v...)`,
		ambiguous,
	))
	t.Run("missing key", run(in(), `del(b)`, func(err error) bool {
		return errors.As(err, &model.MapKeyNotFound{})
	}))
	t.Run("list with an item not in the data", run(in(), `del([a, 5])`, func(err error) bool {
		var notFound model.ErrDeleteTargetNotFound
		return errors.As(err, &notFound) && notFound.Value.Type() == model.TypeInt
	}))
	t.Run("empty list outside the value called on", run(
		model.NewValue(orderedmap.NewMap().Set("a", orderedmap.NewMap().Set("x", int64(1))).Set("e", []any{})),
		`a.del($root.e)`,
		func(err error) bool {
			return errors.As(err, &model.ErrDeleteTargetNotFound{})
		},
	))
	t.Run("value outside the value called on", run(
		model.NewValue(orderedmap.NewMap().Set("a", orderedmap.NewMap().Set("x", int64(1))).Set("n", int64(5))),
		`a.del($root.n)`,
		func(err error) bool {
			return errors.As(err, &model.ErrDeleteTargetNotFound{})
		},
	))
}

// jsonValue reads the JSON document.
func jsonValue(t *testing.T, doc string) *model.Value {
	t.Helper()
	r, err := parsing.Format("json").NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.Read([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

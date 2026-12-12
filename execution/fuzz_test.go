package execution_test

import (
	"context"
	"testing"
	"time"

	"github.com/tomwright/dasel/v3/execution"
	"github.com/tomwright/dasel/v3/parsing"
	_ "github.com/tomwright/dasel/v3/parsing/csv"
	_ "github.com/tomwright/dasel/v3/parsing/hcl"
	_ "github.com/tomwright/dasel/v3/parsing/ini"
	_ "github.com/tomwright/dasel/v3/parsing/json"
	_ "github.com/tomwright/dasel/v3/parsing/kdl"
	_ "github.com/tomwright/dasel/v3/parsing/toml"
	_ "github.com/tomwright/dasel/v3/parsing/xml"
	_ "github.com/tomwright/dasel/v3/parsing/yaml"
)

const fuzzDocument = `{
	"name": "Tom",
	"empty": "",
	"unicode": "Ägir 名前",
	"age": 30,
	"zero": 0,
	"neg": -1.5,
	"ok": true,
	"none": null,
	"tags": ["a", "b", "c"],
	"nums": [3, 1, 2],
	"users": [
		{"name": "Alice", "age": 25, "roles": ["admin"]},
		{"name": "Bob", "age": 17, "roles": []}
	],
	"nested": {"a": {"b": {"c": [1, {"d": "e"}]}}}
}`

// FuzzExecuteSelector checks that executing an arbitrary selector against a
// fixed document never panics, crashes or hangs. Errors are fine.
func FuzzExecuteSelector(f *testing.F) {
	r, err := parsing.Format("json").NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		f.Fatal(err)
	}
	if _, err := r.Read([]byte(fuzzDocument)); err != nil {
		f.Fatal(err)
	}

	// readFile would let generated selectors read from disk.
	funcs := execution.DefaultFuncCollection.Copy().Delete("readFile")

	for _, s := range []string{
		`name`,
		`users.filter(age > 18).map(name)`,
		`users[0].roles[0]`,
		`name[1:3]`,
		`unicode[0:2]`,
		`tags[-1]`,
		`nums.sortBy($this)`,
		`age / zero`,
		`age % 7 + neg * 2`,
		`{n: name, t: [tags..., "d"]}`,
		`..d`,
		`nested.search(key == "c")`,
		`len(tags) == 3 ? "yes" : "no"`,
		`parse("yaml", "a: 1").a`,
		`$x = 1; $x + age`,
		`toInt("12") + toFloat("1.5")`,
		`users.groupBy(age > 18)`,
		`join(",", tags...)`,
		`del(name, tags[0], ..d)`,
		`del(users.filter(age > 18))`,
	} {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 4096 {
			t.Skip()
		}
		// Each run gets its own copy of the document so a selector that
		// assigns values cannot affect later runs.
		doc, err := r.Read([]byte(fuzzDocument))
		if err != nil {
			t.Fatal(err)
		}
		opts := execution.NewOptions(execution.WithFuncs(funcs), execution.WithUnstable())
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = execution.ExecuteSelector(context.Background(), s, doc, opts)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatalf("execution did not finish within 10s for selector %q", s)
		}
	})
}

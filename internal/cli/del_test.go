package cli_test

import (
	"testing"

	_ "github.com/tomwright/dasel/v3/parsing/hcl"
	_ "github.com/tomwright/dasel/v3/parsing/ini"
	_ "github.com/tomwright/dasel/v3/parsing/xml"
)

func TestDel(t *testing.T) {
	const in = `{"name": "app", "server": {"host": "localhost", "debug": true}, "tags": ["a", "tmp", "b"]}`

	t.Run("returns the document it was called on", runTest(testCase{
		args: []string{"-i", "json", `del(server, tags.filter($this == "tmp"))`},
		in:   []byte(in),
		stdout: []byte(`{
    "name": "app",
    "tags": [
        "a",
        "b"
    ]
}
`),
	}))

	t.Run("chained call returns the value it was called on", runTest(testCase{
		args: []string{"-i", "json", "server.del(debug)"},
		in:   []byte(in),
		stdout: []byte(`{
    "host": "localhost"
}
`),
	}))

	t.Run("chained call with root returns the document", runTest(testCase{
		args: []string{"-i", "json", "--root", "server.del(debug)"},
		in:   []byte(in),
		stdout: []byte(`{
    "name": "app",
    "server": {
        "host": "localhost"
    },
    "tags": [
        "a",
        "tmp",
        "b"
    ]
}
`),
	}))

	t.Run("yaml with several documents", runTest(testCase{
		args:   []string{"-i", "yaml", "del(tmp)"},
		in:     []byte("name: a\ntmp: 1\n---\nname: b\ntmp: 2\n"),
		stdout: []byte("name: a\n---\nname: b\n"),
	}))

	t.Run("yaml with several documents, selected from the root", runTest(testCase{
		args:   []string{"-i", "yaml", "del($root.tmp)"},
		in:     []byte("name: a\ntmp: 1\n---\nname: b\ntmp: 2\n"),
		stdout: []byte("name: a\n---\nname: b\n"),
	}))

	t.Run("yaml with several documents, chained call selecting from the root", runTest(testCase{
		args:   []string{"-i", "yaml", "--root", "a.del($root.a.x)"},
		in:     []byte("a:\n  x: 1\n  y: 1\n---\na:\n  x: 2\n  y: 2\n"),
		stdout: []byte("a:\n    y: 1\n---\na:\n    y: 2\n"),
	}))

	t.Run("toml table key and array of tables item", runTest(testCase{
		args: []string{"-i", "toml", "del(server.debug, users[0])"},
		in: []byte(`title = "x"

[server]
host = "h"
debug = true

[[users]]
name = "a"

[[users]]
name = "b"
`),
		stdout: []byte(`title = 'x'

[server]
host = 'h'

[[users]]
name = 'b'
`),
	}))

	t.Run("csv row", runTest(testCase{
		args:   []string{"-i", "csv", "del($this[0])"},
		in:     []byte("name,age\nbob,40\nalice,30\n"),
		stdout: []byte("name,age\nalice,30\n"),
	}))

	t.Run("csv column", runTest(testCase{
		args:   []string{"-i", "csv", "del($this..age)"},
		in:     []byte("name,age\nbob,40\nalice,30\n"),
		stdout: []byte("name\nbob\nalice\n"),
	}))

	t.Run("xml element", runTest(testCase{
		args:   []string{"-i", "xml", "del(config.debug)"},
		in:     []byte("<config>\n  <host>h</host>\n  <debug>true</debug>\n</config>\n"),
		stdout: []byte("<config>\n  <host>h</host>\n</config>\n"),
	}))

	t.Run("ini section key", runTest(testCase{
		args:   []string{"-i", "ini", "del(server.debug)"},
		in:     []byte("[server]\nhost = h\ndebug = true\n"),
		stdout: []byte("[server]\nhost = h\n"),
	}))

	t.Run("hcl attribute", runTest(testCase{
		args:   []string{"-i", "hcl", "del(debug)"},
		in:     []byte("name = \"x\"\ndebug = true\n"),
		stdout: []byte("name = \"x\"\n"),
	}))

	t.Run("kdl node", runTest(testCase{
		args:   []string{"-i", "kdl", "del(debug)"},
		in:     []byte("name \"x\"\ndebug #true\n"),
		stdout: []byte("name \"x\"\n"),
	}))
}

package cli_test

import "testing"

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
}

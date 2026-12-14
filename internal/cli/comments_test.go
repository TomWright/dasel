package cli_test

import (
	"testing"

	_ "github.com/tomwright/dasel/v3/parsing/hcl"
	_ "github.com/tomwright/dasel/v3/parsing/ini"
	_ "github.com/tomwright/dasel/v3/parsing/kdl"
	_ "github.com/tomwright/dasel/v3/parsing/toml"
	_ "github.com/tomwright/dasel/v3/parsing/xml"
)

const commentedUsers = `# the users
users:
    # bob's entry
    - name: bob # bob inline
      age: 40
    # alice's entry
    - name: alice # alice inline
      age: 30
    # charlie's entry
    - name: charlie
      age: 20
# other head
other: 1 # other inline
`

func TestComments(t *testing.T) {
	t.Run("reordering keeps comments with their entries", runTest(testCase{
		args: []string{"-i", "yaml", "--root", "users = users.sortBy(name)"},
		in:   []byte(commentedUsers),
		stdout: []byte(`# the users
users:
    # alice's entry
    - name: alice # alice inline
      age: 30
    # bob's entry
    - name: bob # bob inline
      age: 40
    # charlie's entry
    - name: charlie
      age: 20
# other head
other: 1 # other inline
`),
	}))

	t.Run("assigning a value with comments of its own keeps the comments of the replaced value", runTest(testCase{
		args: []string{"-i", "yaml", "--root", "other = users[1].name"},
		in:   []byte(commentedUsers),
		stdout: []byte(`# the users
users:
    # bob's entry
    - name: bob # bob inline
      age: 40
    # alice's entry
    - name: alice # alice inline
      age: 30
    # charlie's entry
    - name: charlie
      age: 20
# other head
other: alice # other inline
`),
	}))

	t.Run("assigning keeps the comments of the replaced value", runTest(testCase{
		args: []string{"-i", "yaml", "--root", "other = 2"},
		in:   []byte(commentedUsers),
		stdout: []byte(`# the users
users:
    # bob's entry
    - name: bob # bob inline
      age: 40
    # alice's entry
    - name: alice # alice inline
      age: 30
    # charlie's entry
    - name: charlie
      age: 20
# other head
other: 2 # other inline
`),
	}))

	t.Run("assigning to a value with no comments leaves out those of the assigned value", runTest(testCase{
		args: []string{"-i", "yaml", "--root", "a = b"},
		in: []byte(`# about b
b: 1 # b inline
a: 2
`),
		stdout: []byte(`# about b
b: 1 # b inline
a: 1
`),
	}))

	t.Run("building an object keeps the comments of the keys it sets again", runTest(testCase{
		args: []string{"-i", "yaml", "--root", "$root = {$root..., a: 5, d: c, n: c}"},
		in: []byte(`# about a
a: 1 # a inline
# about c
c: 3 # c inline
d: 4
`),
		stdout: []byte(`# about a
a: 5 # a inline
# about c
c: 3 # c inline
d: 3
# about c
n: 3 # c inline
`),
	}))

	t.Run("building an object leaves out the comments of a value set over a key with comments", runTest(testCase{
		args: []string{"-i", "yaml", "--root", "$root = {$root..., a: c}"},
		in: []byte(`# about a
a: 1 # a inline
# about c
c: 3 # c inline
`),
		stdout: []byte(`# about a
a: 3 # a inline
# about c
c: 3 # c inline
`),
	}))

	t.Run("building an object keeps the comments a spread brings to a key set before it", runTest(testCase{
		args: []string{"-i", "yaml", "--root", "$root = {c: 1, $root..., x...}"},
		in: []byte(`# about a
a: 1 # a inline
# about c
c: 3 # c inline
x:
  a: 9
  c: 8 # x.c inline
`),
		stdout: []byte(`c: 8 # x.c inline
# about a
a: 9 # a inline
x:
    a: 9
    c: 8 # x.c inline
`),
	}))

	t.Run("selecting a value doesn't write the comments around it", runTest(testCase{
		args: []string{"-i", "yaml", "users[1]"},
		in:   []byte(commentedUsers),
		stdout: []byte(`name: alice # alice inline
age: 30
`),
	}))

	t.Run("converting keeps comments", runTest(testCase{
		args: []string{"-i", "yaml", "-o", "toml"},
		in:   []byte(commentedUsers),
		stdout: []byte(`# other head
other = 1 # other inline

# the users
# bob's entry
[[users]]
name = 'bob' # bob inline
age = 40

# alice's entry
[[users]]
name = 'alice' # alice inline
age = 30

# charlie's entry
[[users]]
name = 'charlie'
age = 20
`),
	}))

	t.Run("assigning an XML element keeps the comments of the replaced element outside it", runTest(testCase{
		args: []string{"-i", "xml", "--root", "root.c = root.b"},
		in: []byte(`<root>
  <b><!-- inside b --></b>
  <c>1</c>
  <!-- after c -->

  <d>2</d>
</root>
`),
		stdout: []byte(`<root>
  <b>
    <!-- inside b -->
  </b>
  <c></c>
  <!-- after c -->

  <d>2</d>
</root>
`),
	}))

	t.Run("assigning to one of a repeated HCL block keeps the others", runTest(testCase{
		args: []string{"-i", "hcl", "--root", "x[0] = 1"},
		in: []byte(`# first
x {
  a = 1
}
# second
x {
  a = 2
}
`),
		stdout: []byte(`x = [
  # first
  1,
  # second
  {
    a = 2
  },
]
`),
	}))

	t.Run("assigning a block list into a flow list keeps valid YAML", runTest(testCase{
		args: []string{"-i", "yaml", "--root", "os[1] = steps"},
		in: []byte(`os: [a, b]
steps:
    # first
    - uses: x
      with:
        v: 1
        # end of with
`),
		stdout: []byte(`# first
# end of with
os: [a, [{uses: x, with: {v: 1}}]]
steps:
    # first
    - uses: x
      with:
        v: 1
        # end of with
`),
	}))

	for _, tc := range []struct{ format, out string }{
		{"toml", "# about\n\na = '1'\n"},
		{"hcl", "# about\n\na = \"1\"\n"},
		{"kdl", "// about\n\na \"1\"\n"},
		{"xml", "<!-- about -->\n\n<a>1</a>\n"},
	} {
		t.Run("the comment after an INI DEFAULT header is kept in "+tc.format, runTest(testCase{
			args:   []string{"-i", "ini", "-o", tc.format},
			in:     []byte("[DEFAULT] ; about\na = 1\n"),
			stdout: []byte(tc.out),
		}))
	}
}

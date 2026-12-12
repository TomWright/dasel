package cli_test

import (
	"testing"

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
}

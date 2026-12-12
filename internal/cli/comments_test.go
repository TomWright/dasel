package cli_test

import "testing"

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

	t.Run("deleting removes the comments of deleted entries", runTest(testCase{
		args: []string{"-i", "yaml", "--root", `del(users.filter(name == "alice"), other)`},
		in:   []byte(commentedUsers),
		stdout: []byte(`# the users
users:
    # bob's entry
    - name: bob # bob inline
      age: 40
    # charlie's entry
    - name: charlie
      age: 20
`),
	}))

	t.Run("del returns the document it was called on", runTest(testCase{
		args: []string{"-i", "yaml", "del(users)"},
		in:   []byte(commentedUsers),
		stdout: []byte(`# other head
other: 1 # other inline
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
}

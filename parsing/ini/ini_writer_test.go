package ini_test

import (
	"testing"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/ini"
)

func TestIniWriter_ValuesRoundTrip(t *testing.T) {
	values := []string{
		`plain`,
		`C:\data\`,
		`\`,
		`say "hi" \`,
		`it's here\`,
		`"quoted"`,
		`'quoted'`,
		`"it's"`,
		`'say "hi"'`,
		`a"""b\`,
		`#\`,
		`"""wrapped`,
		` padded `,
		` say "hi" `,
		`a # b`,
		`a ; b`,
		"two\nlines",
		"",
	}

	for _, value := range values {
		t.Run(value, func(t *testing.T) {
			section := model.NewMapValue()
			if err := section.SetMapKey("first", model.NewStringValue(value)); err != nil {
				t.Fatal(err)
			}
			if err := section.SetMapKey("second", model.NewStringValue("kept")); err != nil {
				t.Fatal(err)
			}
			doc := model.NewMapValue()
			if err := doc.SetMapKey("s", section); err != nil {
				t.Fatal(err)
			}

			w, err := ini.INI.NewWriter(parsing.DefaultWriterOptions())
			if err != nil {
				t.Fatal(err)
			}
			out, err := w.Write(doc)
			if err != nil {
				t.Fatal(err)
			}

			read := readINI(t, string(out))
			assertKeys(t, read, []string{"s"}, "first", "second")
			got, err := getPath(t, read, "s", "first").StringValue()
			if err != nil {
				t.Fatal(err)
			}
			if got != value {
				t.Errorf("got %q, want %q, from:\n%s", got, value, out)
			}
		})
	}
}

package json_test

import (
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/json"
)

// go-json v0.10.6 panicked with an index out of range when an unterminated
// string contained enough invalid UTF-8 to run past its read buffer.
func TestJSONReader_InvalidUTF8(t *testing.T) {
	read := func(t *testing.T, input string) (string, error) {
		t.Helper()
		r, err := json.JSON.NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatal(err)
		}
		v, err := r.Read([]byte(input))
		if err != nil {
			return "", err
		}
		if !v.IsString() {
			return "", nil
		}
		return v.StringValue()
	}

	invalid := strings.Repeat("\xff", 2000)

	for name, input := range map[string]string{
		"root string":       `"` + invalid,
		"long root string":  `"` + strings.Repeat("\xff", 20000),
		"map value":         `{"a": "` + invalid,
		"map key":           `{"` + invalid,
		"array item":        `[1, "` + invalid,
		"after valid bytes": `"` + "Â" + invalid,
	} {
		t.Run("unterminated "+name, func(t *testing.T) {
			if _, err := read(t, input); err == nil {
				t.Fatal("expected an error")
			}
		})
	}

	t.Run("terminated string", func(t *testing.T) {
		got, err := read(t, `"`+invalid+`"`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if exp := strings.Repeat("�", 2000); got != exp {
			t.Fatalf("expected invalid bytes to be replaced with U+FFFD, got %q", got)
		}
	})
}

// An integer above int64 made the whole document unreadable: reading
// `{"a": 123456789012345678901234567890}` failed with a strconv range error,
// losing every other field with it. Such integers are kept as
// arbitrary-precision ints instead.
func TestJSONReader_BigInt(t *testing.T) {
	const huge = "123456789012345678901234567890"
	const hugeNeg = "-9223372036854775809" // one below math.MinInt64

	reader, err := json.JSON.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	writer, err := json.JSON.NewWriter(parsing.DefaultWriterOptions())
	if err != nil {
		t.Fatal(err)
	}

	doc := []byte(`{
    "big": ` + huge + `,
    "small": 1,
    "neg": ` + hugeNeg + `,
    "arr": [
        ` + huge + `,
        2
    ]
}
`)

	value, err := reader.Read(doc)
	if err != nil {
		t.Fatalf("expected document with big integers to be readable, got: %v", err)
	}

	expectBig := func(v *model.Value, want string) {
		t.Helper()
		if v.Type() != model.TypeInt {
			t.Fatalf("expected type int for %s, got %s", want, v.Type())
		}
		bi, ok := v.BigIntValue()
		if !ok {
			t.Fatalf("expected %s to be a big int, got %s", want, v.String())
		}
		if bi.String() != want {
			t.Fatalf("expected %s, got %s", want, bi.String())
		}
		if _, err := v.IntValue(); !errors.Is(err, model.ErrIntOverflow) {
			t.Fatalf("expected IntValue of %s to overflow int64, got: %v", want, err)
		}
		if !strings.Contains(v.String(), want) {
			t.Fatalf("expected String() of big int to contain %s, got %s", want, v.String())
		}
	}

	bigValue, err := value.GetMapKey("big")
	if err != nil {
		t.Fatal(err)
	}
	expectBig(bigValue, huge)

	smallValue, err := value.GetMapKey("small")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := smallValue.BigIntValue(); ok {
		t.Fatalf("expected small int to stay a plain int, got %s", smallValue.String())
	}
	if got, err := smallValue.IntValue(); err != nil || got != 1 {
		t.Fatalf("expected small int to stay 1, got %d, err: %v", got, err)
	}

	negValue, err := value.GetMapKey("neg")
	if err != nil {
		t.Fatal(err)
	}
	expectBig(negValue, hugeNeg)

	arrValue, err := value.GetMapKey("arr")
	if err != nil {
		t.Fatal(err)
	}
	arr0, err := arrValue.GetSliceIndex(0)
	if err != nil {
		t.Fatal(err)
	}
	expectBig(arr0, huge)
	arr1, err := arrValue.GetSliceIndex(1)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := arr1.IntValue(); err != nil || got != 2 {
		t.Fatalf("expected arr[1] to stay 2, got %d, err: %v", got, err)
	}

	// Equality and ordering work across big and plain ints.
	wantBig, _ := new(big.Int).SetString(huge, 10)
	equal, err := bigValue.EqualTypeValue(model.NewBigIntValue(wantBig))
	if err != nil || !equal {
		t.Fatalf("expected big int to equal itself, equal: %v, err: %v", equal, err)
	}
	less, err := smallValue.LessThan(bigValue)
	if err != nil {
		t.Fatal(err)
	}
	if less, _ := less.BoolValue(); !less {
		t.Fatal("expected small int to be less than big int")
	}
	less, err = bigValue.LessThan(smallValue)
	if err != nil {
		t.Fatal(err)
	}
	if less, _ := less.BoolValue(); less {
		t.Fatal("expected big int not to be less than small int")
	}

	// The int64 boundary itself stays a plain int, and one above it is big.
	maxInt, err := reader.Read([]byte("9223372036854775807"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := maxInt.BigIntValue(); ok {
		t.Fatalf("expected max int64 to stay a plain int, got %s", maxInt.String())
	}
	if got, err := maxInt.IntValue(); err != nil || got != 9223372036854775807 {
		t.Fatalf("expected max int64, got %d, err: %v", got, err)
	}
	aboveMax, err := reader.Read([]byte("9223372036854775808"))
	if err != nil {
		t.Fatal(err)
	}
	expectBig(aboveMax, "9223372036854775808")

	// Writing the document back gives the big integers verbatim, and the
	// output reads back with the same values.
	newDoc, err := writer.Write(value)
	if err != nil {
		t.Fatal(err)
	}
	if string(doc) != string(newDoc) {
		t.Fatalf("expected %s, got %s...\n%s", doc, newDoc, cmp.Diff(string(doc), string(newDoc)))
	}

	reRead, err := reader.Read(newDoc)
	if err != nil {
		t.Fatal(err)
	}
	reBig, err := reRead.GetMapKey("big")
	if err != nil {
		t.Fatal(err)
	}
	expectBig(reBig, huge)
}

// go-json v0.10.6 accepted truncated literals, e.g. reading `nul` as null.
func TestJSONReader_TruncatedLiterals(t *testing.T) {
	for _, input := range []string{`nul`, `tru`, `fals`, `[tru]`, `{"a": nul}`, `[1, fals]`} {
		t.Run(input, func(t *testing.T) {
			r, err := json.JSON.NewReader(parsing.DefaultReaderOptions())
			if err != nil {
				t.Fatal(err)
			}
			if got, err := r.Read([]byte(input)); err == nil {
				t.Fatalf("expected an error, got %s", got.String())
			}
		})
	}
}

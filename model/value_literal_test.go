package model_test

import (
	"errors"
	"testing"

	"github.com/tomwright/dasel/v3/model"
)

func TestValue_IsNull(t *testing.T) {
	v := model.NewNullValue()
	if !v.IsNull() {
		t.Fatalf("expected value to be null")
	}
}

func TestStringIndexRange(t *testing.T) {
	t.Run("positive range", func(t *testing.T) {
		v := model.NewStringValue("hello")
		got, err := v.StringIndexRange(1, 3)
		if err != nil {
			t.Fatal(err)
		}
		s, _ := got.StringValue()
		if s != "ell" {
			t.Errorf("expected 'ell', got %q", s)
		}
	})
	t.Run("negative indices", func(t *testing.T) {
		v := model.NewStringValue("hello")
		got, err := v.StringIndexRange(-3, -1)
		if err != nil {
			t.Fatal(err)
		}
		s, _ := got.StringValue()
		if s != "llo" {
			t.Errorf("expected 'llo', got %q", s)
		}
	})
	t.Run("reverse range", func(t *testing.T) {
		v := model.NewStringValue("hello")
		got, err := v.StringIndexRange(3, 1)
		if err != nil {
			t.Fatal(err)
		}
		s, _ := got.StringValue()
		if s != "lle" {
			t.Errorf("expected 'lle', got %q", s)
		}
	})
	t.Run("out of range returns an error", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			str        string
			start, end int
		}{
			{"end past length", "hello", 3, 10},
			{"start past length", "hello", 10, 12},
			{"negative start past beginning", "hello", -10, 1},
			{"negative end past beginning", "hello", 1, -10},
			{"empty string", "", 0, 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := model.NewStringValue(tc.str).StringIndexRange(tc.start, tc.end)
				var target model.SliceIndexOutOfRange
				if !errors.As(err, &target) {
					t.Fatalf("expected SliceIndexOutOfRange error, got %v", err)
				}
			})
		}
	})
}

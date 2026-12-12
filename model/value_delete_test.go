package model_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/model/orderedmap"
)

func TestValue_DeleteValues(t *testing.T) {
	t.Run("typed go map holding a slice", func(t *testing.T) {
		data := map[string][]int{"a": {1, 2, 3}}
		v := model.NewValue(data)
		a, err := v.GetMapKey("a")
		if err != nil {
			t.Fatal(err)
		}
		item, err := a.GetSliceIndex(1)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DeleteValues(item); err != nil {
			t.Fatal(err)
		}
		if exp := []int{1, 3}; !reflect.DeepEqual(data["a"], exp) {
			t.Errorf("expected %v, got %v", exp, data["a"])
		}
	})

	t.Run("map entries and slice items together", func(t *testing.T) {
		v := model.NewValue(orderedmap.NewMap().
			Set("a", model.NewIntValue(1)).
			Set("b", model.NewIntValue(2)).
			Set("c", model.NewIntValue(3)))
		items := model.NewSliceValue()
		for _, n := range []int64{1, 2, 3} {
			if err := items.Append(model.NewIntValue(n)); err != nil {
				t.Fatal(err)
			}
		}
		if err := v.SetMapKey("items", items); err != nil {
			t.Fatal(err)
		}
		a, _ := v.GetMapKey("a")
		c, _ := v.GetMapKey("c")
		first, _ := items.GetSliceIndex(0)
		last, _ := items.GetSliceIndex(2)
		if err := v.DeleteValues(a, last, c, first); err != nil {
			t.Fatal(err)
		}
		keys, err := v.MapKeys()
		if err != nil {
			t.Fatal(err)
		}
		if exp := []string{"b", "items"}; !reflect.DeepEqual(keys, exp) {
			t.Errorf("expected keys %v, got %v", exp, keys)
		}
		got, err := items.GoValue()
		if err != nil {
			t.Fatal(err)
		}
		if exp := []any{int64(2)}; !reflect.DeepEqual(got, exp) {
			t.Errorf("expected items %v, got %v", exp, got)
		}
	})

	t.Run("deleting itself", func(t *testing.T) {
		v := model.NewMapValue()
		if err := v.DeleteValues(v); !errors.Is(err, model.ErrDeleteSelf) {
			t.Errorf("expected ErrDeleteSelf, got %v", err)
		}
	})

	t.Run("value not in the data", func(t *testing.T) {
		v := model.NewMapValue()
		if err := v.SetMapKey("a", model.NewIntValue(1)); err != nil {
			t.Fatal(err)
		}
		err := v.DeleteValues(model.NewIntValue(1))
		var notFound model.ErrDeleteTargetNotFound
		if !errors.As(err, &notFound) {
			t.Fatalf("expected ErrDeleteTargetNotFound, got %v", err)
		}
		if notFound.Value.Type() != model.TypeInt {
			t.Errorf("expected the int to be reported, got %s", notFound.Value.Type())
		}
	})

	t.Run("nothing to delete", func(t *testing.T) {
		v := model.NewMapValue()
		if err := v.DeleteValues(); err != nil {
			t.Errorf("expected no error, got %v", err)
		}
	})

	t.Run("value read again after being selected", func(t *testing.T) {
		shared := model.NewValue(orderedmap.NewMap().Set("k", model.NewIntValue(1)))
		v := model.NewValue(orderedmap.NewMap().Set("x", shared).Set("y", shared))
		x, _ := v.GetMapKey("x")
		selected, err := model.Select(x)
		if err != nil {
			t.Fatal(err)
		}
		// Reading the same value from y must not change which entry is deleted.
		y, _ := v.GetMapKey("y")
		k, _ := y.GetMapKey("k")
		more, err := model.Select(k)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DeleteSelections(selected, more); err != nil {
			t.Fatal(err)
		}
		keys, _ := v.MapKeys()
		if exp := []string{"y"}; !reflect.DeepEqual(keys, exp) {
			t.Errorf("expected keys %v, got %v", exp, keys)
		}
		if keys, _ := shared.MapKeys(); len(keys) != 0 {
			t.Errorf("expected k to be deleted, got keys %v", keys)
		}
	})
}

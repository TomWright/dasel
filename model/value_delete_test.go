package model_test

import (
	"errors"
	"reflect"
	"strconv"
	"sync"
	"testing"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/model/orderedmap"
)

func TestValue_DeleteValues(t *testing.T) {
	t.Run("typed go map holding a slice", func(t *testing.T) {
		data := map[string][]int{"a": {1, 2, 3}}
		v := model.NewValue(data)
		// Values read from native Go maps are made anew on each read, so are
		// read from a tracked value to record where they were read from.
		a, err := v.Tracked().GetMapKey("a")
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

	t.Run("value held by two keys, not read from a tracked value", func(t *testing.T) {
		shared := model.NewValue(orderedmap.NewMap().Set("k", model.NewIntValue(1)))
		v := model.NewValue(orderedmap.NewMap().Set("x", shared).Set("y", shared))
		x, _ := v.GetMapKey("x")
		err := v.DeleteValues(x)
		var ambiguous model.ErrDeleteAmbiguous
		if !errors.As(err, &ambiguous) {
			t.Fatalf("expected ErrDeleteAmbiguous, got %v", err)
		}
		if keys, _ := v.MapKeys(); !reflect.DeepEqual(keys, []string{"x", "y"}) {
			t.Errorf("expected nothing to be deleted, got keys %v", keys)
		}
	})

	t.Run("native value not read from a tracked value", func(t *testing.T) {
		data := map[string]any{"a": int64(1)}
		v := model.NewValue(data)
		a, err := v.GetMapKey("a")
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DeleteValues(a); !errors.As(err, &model.ErrDeleteTargetNotFound{}) {
			t.Errorf("expected ErrDeleteTargetNotFound, got %v", err)
		}
	})

	t.Run("value read from a tracked value outside the data", func(t *testing.T) {
		v := model.NewValue(orderedmap.NewMap().Set("a", model.NewIntValue(1)))
		other := model.NewValue(orderedmap.NewMap().Set("a", model.NewIntValue(1)))
		a, _ := other.Tracked().GetMapKey("a")
		if err := v.DeleteValues(a); !errors.As(err, &model.ErrDeleteTargetNotFound{}) {
			t.Errorf("expected ErrDeleteTargetNotFound, got %v", err)
		}
	})

	t.Run("value read again after being selected", func(t *testing.T) {
		shared := model.NewValue(orderedmap.NewMap().Set("k", model.NewIntValue(1)))
		v := model.NewValue(orderedmap.NewMap().Set("x", shared).Set("y", shared))
		tracked := v.Tracked()
		x, _ := tracked.GetMapKey("x")
		// Reading the same value from y must not change which entry is deleted.
		y, _ := tracked.GetMapKey("y")
		k, _ := y.GetMapKey("k")
		if err := v.DeleteValues(x, k); err != nil {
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

func TestValue_Tracked(t *testing.T) {
	newList := func(t *testing.T) *model.Value {
		list := model.NewSliceValue()
		for _, n := range []int64{1, 2, 3} {
			if err := list.Append(model.NewIntValue(n)); err != nil {
				t.Fatal(err)
			}
		}
		return model.NewValue(orderedmap.NewMap().Set("l", list))
	}

	t.Run("reads from a value that is not tracked change nothing", func(t *testing.T) {
		v := newList(t)
		l, err := v.GetMapKey("l")
		if err != nil {
			t.Fatal(err)
		}
		// Reads may run at the same time, such as from goroutines sharing
		// parsed data, so must not write to the values read.
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range 3 {
					if _, err := l.GetSliceIndex(i); err != nil {
						t.Error(err)
					}
				}
			}()
		}
		wg.Wait()
		first, _ := l.GetSliceIndex(0)
		again, _ := l.GetSliceIndex(0)
		if first != again {
			t.Error("expected the stored value to be returned as it is")
		}
	})

	t.Run("reads from a value that is not tracked allocate nothing more", func(t *testing.T) {
		v := newList(t)
		l, _ := v.GetMapKey("l")
		untracked := testing.AllocsPerRun(100, func() {
			_, _ = l.GetSliceIndex(1)
		})
		tracked := l.Tracked()
		withTracking := testing.AllocsPerRun(100, func() {
			_, _ = tracked.GetSliceIndex(1)
		})
		if withTracking <= untracked {
			t.Fatalf("expected tracked reads to allocate the copy, got %v and %v", withTracking, untracked)
		}
		// The same as before tracking was added: the unpacked slice and the
		// value reflect makes of its item.
		if untracked > 2 {
			t.Errorf("expected at most 2 allocations for an untracked read, got %v", untracked)
		}
	})

	t.Run("deletes the entry read even if the value is held by others", func(t *testing.T) {
		v := newList(t)
		l, _ := v.GetMapKey("l")
		shared, _ := l.GetSliceIndex(0)
		if err := l.SetSliceIndex(2, shared); err != nil {
			t.Fatal(err)
		}
		tl, _ := v.Tracked().GetMapKey("l")
		last, _ := tl.GetSliceIndex(2)
		if err := v.DeleteValues(last); err != nil {
			t.Fatal(err)
		}
		got, err := l.GoValue()
		if err != nil {
			t.Fatal(err)
		}
		if exp := []any{int64(1), int64(2)}; !reflect.DeepEqual(got, exp) {
			t.Errorf("expected %v, got %v", exp, got)
		}
	})

	t.Run("deleting from a tracked value updates it", func(t *testing.T) {
		// A slice that can't be changed in place is replaced.
		v := model.NewValue(reflect.ValueOf([]int{1, 2, 3}))
		tracked := v.Tracked()
		first, _ := tracked.GetSliceIndex(0)
		if err := tracked.DeleteValues(first); err != nil {
			t.Fatal(err)
		}
		for _, got := range []*model.Value{v, tracked} {
			if exp := []int{2, 3}; !reflect.DeepEqual(got.Interface(), exp) {
				t.Errorf("expected %v, got %v", exp, got.Interface())
			}
		}
	})

	t.Run("a list of values read from a tracked value is not looked for", func(t *testing.T) {
		// Its items are deleted without reading the whole value, which
		// would make a tracked copy of every entry.
		m := orderedmap.NewMap()
		for i := range 1000 {
			m.Set(strconv.Itoa(i), model.NewIntValue(int64(i)))
		}
		v := model.NewValue(m)
		allocs := testing.AllocsPerRun(10, func() {
			item, err := v.Tracked().GetMapKey("0")
			if err != nil {
				t.Fatal(err)
			}
			list := model.NewSliceValue()
			if err := list.Append(item); err != nil {
				t.Fatal(err)
			}
			if err := v.DeleteValues(list); err != nil {
				t.Fatal(err)
			}
			m.Set("0", model.NewIntValue(0))
		})
		if allocs > 100 {
			t.Errorf("expected fewer than 100 allocations, got %v", allocs)
		}
	})

	t.Run("tracking a tracked value", func(t *testing.T) {
		v := newList(t).Tracked()
		if v.Tracked() != v {
			t.Error("expected the tracked value to be returned as it is")
		}
	})
}

package model

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
)

// ErrDeleteSelf is returned when a value is asked to delete itself.
var ErrDeleteSelf = errors.New("cannot delete a value from itself")

// ErrDeleteTargetNotFound is returned when a value given to DeleteValues is
// not an entry of any map or slice within the value being deleted from.
type ErrDeleteTargetNotFound struct {
	Value *Value
}

// Error returns the error message.
func (e ErrDeleteTargetNotFound) Error() string {
	return fmt.Sprintf("could not find %s value to delete: it is not part of the data being deleted from", e.Value.Type())
}

// ErrDeleteAmbiguous is returned when a value given to DeleteValues was not
// read from a tracked value, and is held by more than one entry within the
// value being deleted from, so which of them to delete it from is not known.
type ErrDeleteAmbiguous struct {
	Value *Value
}

// Error returns the error message.
func (e ErrDeleteAmbiguous) Error() string {
	return fmt.Sprintf("could not delete %s value: it is held by more than one entry, so select it by its path", e.Value.Type())
}

// tracking records the map or slice entry a value was read from, for a value
// read from a tracked value.
type tracking struct {
	// base is the value as it is read without tracking.
	base *Value
	// parent is the tracked map or slice the value was read from, or nil for
	// the value tracking began from.
	parent *Value
	key    string
	// index is the slice index the value was read from, or -1 for a map entry.
	index int
	// stored is true if base is the *Value held by the map or slice, rather
	// than one made for the read, as for an entry of a native Go map or slice.
	stored bool
	// setFn writes a value back to the entry, as base.setFn did when it was read.
	setFn func(*Value) error
}

// Tracked returns a copy of v that records, on each value read from it and on
// each value read from those in turn, the map or slice entry it was read from.
// DeleteValues deletes a value read this way from that entry, even if the same
// value is held by other entries too.
// Reading from a value that is not tracked records nothing.
func (v *Value) Tracked() *Value {
	if v.track != nil {
		return v
	}
	return &Value{
		value:    v.value,
		Metadata: v.Metadata,
		setFn:    v.setFn,
		track:    &tracking{base: v, index: -1, setFn: v.setFn},
	}
}

// readEntry returns child, which was read from the entry of v at the given key
// or index. If v is tracked, it returns a copy of child that records the entry.
func (v *Value) readEntry(child *Value, key string, index int, stored bool) *Value {
	if v.track == nil {
		return child
	}
	return &Value{
		value:    child.value,
		Metadata: child.Metadata,
		setFn:    child.setFn,
		track: &tracking{
			base:   child,
			parent: v,
			key:    key,
			index:  index,
			stored: stored,
			setFn:  child.setFn,
		},
	}
}

// untracked returns the value as it is read without tracking.
func (v *Value) untracked() *Value {
	if v.track != nil {
		return v.track.base
	}
	return v
}

// DeleteValues removes each of the given values from the map or slice entry
// that holds it within v.
//
// A value read from v.Tracked(), or from a tracked value holding v, is
// deleted from the entry it was read from, which must be within v. Any other
// value is looked for within v by identity, and must be held by exactly one
// entry. The entries of native Go maps and slices are made anew on each read,
// so they can only be found by reading them from a tracked value.
// A list that is not itself an entry within v, such as the result of a
// filter, a spread or a branch, has each of its items deleted instead.
// Every value is found before anything is removed, so deleting several
// entries of the same slice, or an entry and one of its children, is safe.
func (v *Value) DeleteValues(targets ...*Value) error {
	d := &deleter{v: v.untracked(), groups: map[any]*deleteGroup{}}
	for _, t := range targets {
		if err := d.add(t); err != nil {
			return err
		}
	}
	return d.apply()
}

// deleter finds the entries to delete from v.
type deleter struct {
	v      *Value
	groups map[any]*deleteGroup
	order  []*deleteGroup
	// entries holds the tracked value read from each entry within v, by the
	// value it holds and by the storage of the map or slice it holds. It is
	// filled when a value that was not read from a tracked value is looked for.
	entries map[any][]*Value
}

// deleteGroup holds the entries to delete from one map or slice.
type deleteGroup struct {
	// container is a tracked value holding the map or slice.
	container *Value
	// depth is how deep the map or slice is within the value tracking began from.
	depth   int
	keys    []string
	indexes map[int]struct{}
}

func (d *deleter) add(t *Value) error {
	if d.isSelf(t) {
		return ErrDeleteSelf
	}
	if t.track != nil {
		if !d.isInside(t) {
			return ErrDeleteTargetNotFound{Value: t}
		}
		d.addEntry(t)
		return nil
	}

	b := t.untracked()
	// A list of values read from a tracked value, such as a filter result,
	// was made along the way, so isn't itself in v.
	if b.IsSlice() && heldValuesTracked(b) {
		return d.addItems(b)
	}
	found, err := d.lookup(b)
	if err != nil {
		return err
	}
	switch {
	case len(found) == 1:
		d.addEntry(found[0])
		return nil
	case len(found) > 1:
		return ErrDeleteAmbiguous{Value: b}
	case b.IsSlice():
		return d.addItems(b)
	default:
		return ErrDeleteTargetNotFound{Value: b}
	}
}

// addItems adds each item of a list that is not itself in v.
func (d *deleter) addItems(list *Value) error {
	return list.RangeSlice(func(_ int, item *Value) error {
		return d.add(item)
	})
}

// errStopRange stops ranging over a map or slice early.
var errStopRange = errors.New("stop range")

// heldValuesTracked returns true if every item of the list, and of each list
// within it that isn't tracked, was read from a tracked value.
func heldValuesTracked(list *Value) bool {
	res := true
	_ = list.RangeSlice(func(_ int, item *Value) error {
		if item.track == nil && (!item.IsSlice() || !heldValuesTracked(item)) {
			res = false
			return errStopRange
		}
		return nil
	})
	return res
}

// isSelf returns true if t holds the value being deleted from.
func (d *deleter) isSelf(t *Value) bool {
	b := t.untracked()
	if b == d.v {
		return true
	}
	k := storageKey(b)
	return k != nil && k == storageKey(d.v)
}

// isInside returns true if t, which was read from a tracked value, was read
// from within the value being deleted from. The value tracking began from,
// such as $root, holds that value rather than being held by it.
func (d *deleter) isInside(t *Value) bool {
	for p := t.track.parent; p != nil; p = p.track.parent {
		if d.isSelf(p) {
			return true
		}
	}
	return false
}

// lookup returns the tracked values read from each entry within v that holds
// b, or failing that, the storage of the map or slice b holds, as a variable
// it was assigned to does.
func (d *deleter) lookup(b *Value) ([]*Value, error) {
	if d.entries == nil {
		d.entries = map[any][]*Value{}
		if err := d.index(d.v.Tracked(), map[any]struct{}{}); err != nil {
			return nil, err
		}
	}
	if found := d.entries[b]; len(found) > 0 {
		return found, nil
	}
	if k := storageKey(b); k != nil {
		return d.entries[k], nil
	}
	return nil, nil
}

// index records the tracked value read from each entry within c.
func (d *deleter) index(c *Value, seen map[any]struct{}) error {
	if k := storageKey(c); k != nil {
		// The same map or slice can be held by more than one entry, or by itself.
		if _, ok := seen[k]; ok {
			return nil
		}
		seen[k] = struct{}{}
	}
	add := func(child *Value) error {
		base := child.untracked()
		d.entries[base] = append(d.entries[base], child)
		if k := storageKey(base); k != nil {
			d.entries[k] = append(d.entries[k], child)
		}
		return d.index(child, seen)
	}
	switch {
	case c.IsMap():
		if !c.hasStringKeys() {
			// Its entries can't be read by key, so can't be deleted.
			return nil
		}
		return c.RangeMap(func(_ string, child *Value) error {
			return add(child)
		})
	case c.IsSlice():
		return c.RangeSlice(func(_ int, child *Value) error {
			return add(child)
		})
	default:
		return nil
	}
}

// storageID identifies the storage behind a map or slice.
type storageID struct {
	ptr uintptr
	// len is the length of a slice, as slices of different lengths can share
	// storage, or -1 for a map.
	len int
}

// storageKey returns the storage behind the map or slice v holds, which is
// the same for every value holding it, or nil for any other value. An empty
// slice has no storage of its own.
func storageKey(v *Value) any {
	if v.isDencodingMap() {
		m, err := v.dencodingMapValue()
		if err != nil {
			return nil
		}
		return storageID{ptr: reflect.ValueOf(m).Pointer(), len: -1}
	}
	rv := v.unpackKindsValue(reflect.Interface, reflect.Pointer)
	switch rv.Kind() {
	case reflect.Map:
		if rv.IsNil() {
			return nil
		}
		return storageID{ptr: rv.Pointer(), len: -1}
	case reflect.Slice:
		if rv.Len() == 0 {
			return nil
		}
		return storageID{ptr: rv.Pointer(), len: rv.Len()}
	default:
		return nil
	}
}

// hasStringKeys returns true if the map is keyed by strings.
func (v *Value) hasStringKeys() bool {
	if v.isDencodingMap() {
		return true
	}
	rv := v.unpackKindsValue(reflect.Interface, reflect.Pointer)
	return rv.Kind() == reflect.Map && rv.Type().Key().Kind() == reflect.String
}

// entryKey identifies an entry of a map or slice.
type entryKey struct {
	container any
	key       string
	index     int
}

// containerKey identifies the map or slice the tracked value c holds, and
// returns how deep it is within the value tracking began from. A map or slice
// stored as a *Value is the same however it was read. Any other, such as one
// held by a native Go map or slice, is identified by the entry it was read from.
func containerKey(c *Value) (any, int) {
	t := c.track
	if t.parent == nil {
		return t.base, 0
	}
	parentKey, depth := containerKey(t.parent)
	if t.stored {
		return t.base, depth + 1
	}
	return entryKey{container: parentKey, key: t.key, index: t.index}, depth + 1
}

// addEntry adds the entry the tracked value t was read from.
func (d *deleter) addEntry(t *Value) {
	tr := t.track
	key, depth := containerKey(tr.parent)
	g, ok := d.groups[key]
	if !ok {
		g = &deleteGroup{
			container: tr.parent,
			depth:     depth,
			indexes:   map[int]struct{}{},
		}
		d.groups[key] = g
		d.order = append(d.order, g)
	}
	if tr.index >= 0 {
		g.indexes[tr.index] = struct{}{}
		return
	}
	g.keys = append(g.keys, tr.key)
}

// apply deletes the entries found.
func (d *deleter) apply() error {
	// Slices are rebuilt before map keys are deleted, as a slice held by a
	// native Go map is written back to its key, which must not bring back a
	// deleted key. A slice within another is rebuilt first, as it is written
	// back to its entry in the other.
	sliceGroups := make([]*deleteGroup, 0, len(d.order))
	for _, g := range d.order {
		if len(g.indexes) > 0 {
			sliceGroups = append(sliceGroups, g)
		}
	}
	slices.SortStableFunc(sliceGroups, func(a, b *deleteGroup) int {
		return b.depth - a.depth
	})
	self := storageKey(d.v)
	for _, g := range sliceGroups {
		// A slice read from a native Go map is a copy of the one the value
		// being deleted from holds, which must hold the new slice too.
		isSelf := self != nil && g.container.untracked() != d.v && storageKey(g.container) == self
		kept, err := g.container.deleteSliceIndexes(g.indexes)
		if err != nil {
			return err
		}
		if isSelf {
			d.v.setSlice(kept)
		}
	}
	for _, g := range d.order {
		if len(g.keys) == 0 {
			continue
		}
		if err := g.container.untracked().deleteMapKeys(g.keys); err != nil {
			return err
		}
	}
	return nil
}

// deleteMapKeys removes the given keys from the map.
func (v *Value) deleteMapKeys(keys []string) error {
	if v.isDencodingMap() {
		m, err := v.dencodingMapValue()
		if err != nil {
			return fmt.Errorf("error getting map: %w", err)
		}
		m.DeleteKeys(keys...)
		return nil
	}
	for _, key := range keys {
		if err := v.DeleteMapKey(key); err != nil {
			return fmt.Errorf("error deleting map key %q: %w", key, err)
		}
	}
	return nil
}

// deleteSliceIndexes removes the given indexes from the slice held by the
// tracked value c, in place where it can, and returns the new slice.
func (c *Value) deleteSliceIndexes(remove map[int]struct{}) (reflect.Value, error) {
	base := c.untracked()
	setFn := base.setFn
	stored := false
	if c.track != nil {
		setFn = c.track.setFn
		stored = c.track.stored
	}

	unpacked := base.UnpackKinds(reflect.Interface, reflect.Pointer)
	if !unpacked.isSlice() {
		return reflect.Value{}, ErrUnexpectedType{
			Expected: TypeSlice,
			Actual:   base.Type(),
		}
	}
	sv := unpacked.value
	kept := reflect.MakeSlice(sv.Type(), 0, sv.Len())
	for i := 0; i < sv.Len(); i++ {
		if _, ok := remove[i]; !ok {
			kept = reflect.Append(kept, sv.Index(i))
		}
	}

	if setFn != nil && !stored && !sv.CanSet() {
		// The value holds a copy of the slice, made when it was read from a
		// native Go map, so it holds the new slice, which is written back.
		base.value = kept
		if err := setFn(base); err != nil {
			return reflect.Value{}, err
		}
	} else {
		base.setSlice(kept)
	}
	if c != base {
		c.value = base.value
	}
	return kept, nil
}

// setSlice makes v hold the given slice in place of the one it holds.
func (v *Value) setSlice(kept reflect.Value) {
	sv := v.unpackKindsValue(reflect.Interface, reflect.Pointer)
	switch {
	case sv.CanSet():
		sv.Set(kept)
	case !setInterface(v.value, kept):
		// The value is the only holder of the slice, such as one stored as
		// a *Value or given to DeleteValues, so it holds the new slice.
		v.value = kept
	}
}

// setInterface sets the first settable interface that rv is or points to,
// such as an element of a native Go slice, to the given value, and returns
// true if there is one.
func setInterface(rv reflect.Value, to reflect.Value) bool {
	for cur := rv; (cur.Kind() == reflect.Interface || cur.Kind() == reflect.Pointer) && !cur.IsNil(); cur = cur.Elem() {
		if cur.Kind() == reflect.Interface && cur.CanSet() {
			cur.Set(to)
			return true
		}
	}
	return false
}

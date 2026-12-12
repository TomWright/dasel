package model

import (
	"errors"
	"fmt"
	"reflect"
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

// location identifies an entry within a map or slice.
type location struct {
	container uintptr
	key       string
	index     int // -1 for map entries.
}

// readFrom records the entry a value was last read from.
// A value that is not stored as a *Value (e.g. an entry of a native Go map or
// slice) is created on each read, so this is the only way to find its entry
// again. A value that is stored as a *Value can be held by more than one
// entry, e.g. after being assigned to another key, and this tells them apart.
func (v *Value) readFrom(container uintptr, key string, index int) {
	if v.loc == nil {
		v.loc = &location{}
	}
	*v.loc = location{container: container, key: key, index: index}
}

// deleteMatch is an entry that has been found to hold a value being deleted.
type deleteMatch struct {
	container *Value
	key       string
	index     int // -1 for map entries.
	loc       location
}

type valueDeleter struct {
	candidates []*Value
	// readFrom is where each candidate was last read from, taken before
	// walking the data, which reads every value again.
	readFrom []*location
	byPtr    map[*Value][]int
	byLoc    map[location][]int
	ptrMatch [][]deleteMatch
	locMatch [][]deleteMatch
	seen     map[uintptr]struct{}
	// slices holds every slice walked, children before parents, so that
	// nested slices are rebuilt before the slices containing them.
	slices []*Value
}

// DeleteValues removes each of the given values from the map or slice that
// holds it, searching every map and slice within v.
// Values are matched by identity, so each must have been read from v. A value
// held by more than one entry is deleted from the entry it was read from.
// A slice that is not itself part of v, such as the result of a filter or a
// recursive descent, has each of its items deleted instead, as do branches.
// Every value is found before anything is removed, so deleting several
// entries of the same slice, or an entry and one of its children, is safe.
func (v *Value) DeleteValues(targets ...*Value) error {
	targets, err := flattenBranches(targets)
	if err != nil {
		return err
	}

	// Candidates are the targets followed by the items of any target that is
	// a slice, in case the slice itself is not part of v.
	candidates := make([]*Value, 0, len(targets))
	items := make([][]int, len(targets))
	for _, t := range targets {
		if t == v {
			return ErrDeleteSelf
		}
		candidates = append(candidates, t)
	}
	for i, t := range targets {
		if !t.IsSlice() {
			continue
		}
		if err := t.rangeSliceUntracked(func(item *Value) error {
			items[i] = append(items[i], len(candidates))
			candidates = append(candidates, item)
			return nil
		}); err != nil {
			return err
		}
	}

	d := &valueDeleter{
		candidates: candidates,
		readFrom:   make([]*location, len(candidates)),
		byPtr:      map[*Value][]int{},
		byLoc:      map[location][]int{},
		ptrMatch:   make([][]deleteMatch, len(candidates)),
		locMatch:   make([][]deleteMatch, len(candidates)),
		seen:       map[uintptr]struct{}{},
	}
	for i, c := range candidates {
		d.byPtr[c] = append(d.byPtr[c], i)
		if c.loc != nil {
			loc := *c.loc
			d.readFrom[i] = &loc
			d.byLoc[loc] = append(d.byLoc[loc], i)
		}
	}

	if err := d.walk(v); err != nil {
		return err
	}

	matches := make([]deleteMatch, 0)
	for i, t := range targets {
		if m := d.matches(i); len(m) > 0 {
			matches = append(matches, m...)
			continue
		}
		if !t.IsSlice() {
			return ErrDeleteTargetNotFound{Value: t}
		}
		for _, c := range items[i] {
			m := d.matches(c)
			if len(m) == 0 {
				return ErrDeleteTargetNotFound{Value: candidates[c]}
			}
			matches = append(matches, m...)
		}
	}

	mapDeletes := map[*Value][]string{}
	mapOrder := make([]*Value, 0)
	sliceDeletes := map[*Value]map[int]struct{}{}
	for _, m := range matches {
		if m.index < 0 {
			if _, ok := mapDeletes[m.container]; !ok {
				mapOrder = append(mapOrder, m.container)
			}
			mapDeletes[m.container] = append(mapDeletes[m.container], m.key)
			continue
		}
		if sliceDeletes[m.container] == nil {
			sliceDeletes[m.container] = map[int]struct{}{}
		}
		sliceDeletes[m.container][m.index] = struct{}{}
	}

	// Slices are rebuilt before map keys are deleted, as a slice held in a map
	// may be written back to its key, which must not bring back a deleted key.
	for _, s := range d.slices {
		indexes, ok := sliceDeletes[s]
		if !ok {
			continue
		}
		if err := s.deleteSliceIndexes(indexes); err != nil {
			return err
		}
	}
	for _, m := range mapOrder {
		if err := m.deleteMapKeys(mapDeletes[m]); err != nil {
			return err
		}
	}

	return nil
}

// flattenBranches returns the targets with each branch replaced by its items.
func flattenBranches(targets []*Value) ([]*Value, error) {
	res := make([]*Value, 0, len(targets))
	for _, t := range targets {
		if !t.IsBranch() {
			res = append(res, t)
			continue
		}
		if err := t.rangeSliceUntracked(func(item *Value) error {
			res = append(res, item)
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return res, nil
}

// rangeSliceUntracked calls fn for each item of the slice without recording
// where the items were read from, so that what they were selected from is kept.
func (v *Value) rangeSliceUntracked(fn func(*Value) error) error {
	length, err := v.SliceLen()
	if err != nil {
		return fmt.Errorf("error getting slice length: %w", err)
	}
	for i := 0; i < length; i++ {
		item, err := v.getSliceIndex(i, false)
		if err != nil {
			return fmt.Errorf("error getting slice index %d: %w", i, err)
		}
		if err := fn(item); err != nil {
			return err
		}
	}
	return nil
}

// matches returns where the candidate was found.
// A value stored in the data is matched by identity. Only fall back to the
// location it was read from when it is not stored anywhere.
func (d *valueDeleter) matches(candidate int) []deleteMatch {
	found := d.ptrMatch[candidate]
	if len(found) == 0 {
		return d.locMatch[candidate]
	}
	// A value held by more than one entry, and selected once, is deleted
	// from the entry it was read from. A value selected more than once is
	// deleted from every entry, as each selection may have been a different one.
	from := d.readFrom[candidate]
	if len(found) == 1 || from == nil || len(d.byPtr[d.candidates[candidate]]) > 1 {
		return found
	}
	for _, m := range found {
		if m.loc == *from {
			return []deleteMatch{m}
		}
	}
	return found
}

func (d *valueDeleter) match(child *Value, m deleteMatch) {
	for _, i := range d.byPtr[child] {
		d.ptrMatch[i] = append(d.ptrMatch[i], m)
	}
	if child.isDaselValue() {
		if inner, err := child.daselValue(); err == nil {
			for _, i := range d.byPtr[inner] {
				d.ptrMatch[i] = append(d.ptrMatch[i], m)
			}
		}
	}
	for _, i := range d.byLoc[m.loc] {
		d.locMatch[i] = append(d.locMatch[i], m)
	}
}

// visit returns false if the container has already been walked.
func (d *valueDeleter) visit(id uintptr) bool {
	if id == 0 {
		return true
	}
	if _, ok := d.seen[id]; ok {
		return false
	}
	d.seen[id] = struct{}{}
	return true
}

func (d *valueDeleter) walk(v *Value) error {
	switch {
	case v.IsMap():
		id := v.containerID()
		if !d.visit(id) {
			return nil
		}
		return v.RangeMap(func(key string, child *Value) error {
			d.match(child, deleteMatch{container: v, key: key, index: -1, loc: location{container: id, key: key, index: -1}})
			return d.walk(child)
		})
	case v.IsSlice():
		id := v.containerID()
		if !d.visit(id) {
			return nil
		}
		if err := v.RangeSlice(func(i int, child *Value) error {
			d.match(child, deleteMatch{container: v, index: i, loc: location{container: id, index: i}})
			return d.walk(child)
		}); err != nil {
			return err
		}
		d.slices = append(d.slices, v)
	}
	return nil
}

// containerID returns an identifier for the storage behind a map or slice,
// which stays the same however many times the value is read.
func (v *Value) containerID() uintptr {
	if v.isDencodingMap() {
		m, err := v.dencodingMapValue()
		if err != nil {
			return 0
		}
		return reflect.ValueOf(m).Pointer()
	}
	unpacked := v.unpackKindsValue(reflect.Interface, reflect.Pointer)
	switch unpacked.Kind() {
	case reflect.Map, reflect.Slice:
		return unpacked.Pointer()
	default:
		return 0
	}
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

// deleteSliceIndexes removes the given indexes from the slice, in place.
func (v *Value) deleteSliceIndexes(remove map[int]struct{}) error {
	unpacked := v.UnpackKinds(reflect.Interface, reflect.Pointer)
	if !unpacked.isSlice() {
		return ErrUnexpectedType{
			Expected: TypeSlice,
			Actual:   v.Type(),
		}
	}
	sv := unpacked.value
	kept := reflect.MakeSlice(sv.Type(), 0, sv.Len())
	for i := 0; i < sv.Len(); i++ {
		if _, ok := remove[i]; !ok {
			kept = reflect.Append(kept, sv.Index(i))
		}
	}

	if sv.CanSet() {
		sv.Set(kept)
		return nil
	}
	// The slice is a copy of a map entry, so write it back to the map.
	if v.setFn != nil {
		return v.setFn(NewValue(kept))
	}
	// The slice is held in an addressable interface, e.g. an element of a native slice.
	for cur := v.value; (cur.Kind() == reflect.Interface || cur.Kind() == reflect.Pointer) && !cur.IsNil(); cur = cur.Elem() {
		if cur.Kind() == reflect.Interface && cur.CanSet() {
			cur.Set(kept)
			return nil
		}
	}
	return fmt.Errorf("could not delete from slice: slice cannot be modified")
}

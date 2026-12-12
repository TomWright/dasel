package model

import (
	"errors"
	"fmt"
	"reflect"
	"sync/atomic"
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

// read is an entry a value was read from.
type read struct {
	loc location
	// epoch is readEpoch at the time of the read, so that the reads made while
	// an argument was evaluated can be told apart from earlier ones.
	epoch uint64
}

// maxReads is how many of the entries a value was read from are kept.
// Reading a value from a list made along the way, such as a filter result,
// uses one up, so several are kept to still know the entry in the data it
// was read from before that.
const maxReads = 8

// readEpoch is moved on by MarkReads and recorded with each read.
var readEpoch atomic.Uint64

// readLog holds the entries a value was most recently read from, each once.
// Only last.epoch is changed once it is set: reading from another entry
// replaces the whole log, so a log is never seen half changed.
type readLog struct {
	last read
	// earlier are the entries it was read from before that, oldest first.
	earlier []read
}

// readFrom records an entry the value was read from.
// A value that is not stored as a *Value (e.g. an entry of a native Go map or
// slice) is created on each read, so this is the only way to find its entry
// again. A value that is stored as a *Value can be held by more than one
// entry, e.g. after being assigned to another key, and this tells them apart.
// Values are also read from lists that aren't part of the data, such as a
// filter result, so a few earlier entries are kept alongside the last one.
// Reading the same entry again only updates when it was read.
func (v *Value) readFrom(container uintptr, key string, index int) {
	loc := location{container: container, key: key, index: index}
	epoch := readEpoch.Load()
	l := v.reads
	if l != nil && l.last.loc == loc {
		if l.last.epoch != epoch {
			l.last.epoch = epoch
		}
		return
	}
	next := &readLog{last: read{loc: loc, epoch: epoch}}
	if l != nil {
		earlier := make([]read, 0, len(l.earlier)+1)
		for _, r := range l.earlier {
			if r.loc != loc {
				earlier = append(earlier, r)
			}
		}
		earlier = append(earlier, l.last)
		if len(earlier) > maxReads-1 {
			earlier = earlier[len(earlier)-(maxReads-1):]
		}
		next.earlier = earlier
	}
	v.reads = next
}

// readHistory returns a copy of the entries the value was read from, oldest first.
func (v *Value) readHistory() []read {
	l := v.reads
	if l == nil {
		return nil
	}
	res := make([]read, 0, len(l.earlier)+1)
	res = append(res, l.earlier...)
	return append(res, l.last)
}

// ReadMark marks a point in the reads of map and slice entries, for SelectSince.
type ReadMark struct {
	epoch uint64
}

// MarkReads returns a mark for the reads made from now on.
func MarkReads() ReadMark {
	return ReadMark{epoch: readEpoch.Add(1)}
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
	// reads are the entries each candidate had been read from when it was
	// selected, as walking the data, or selecting other values, reads them again.
	reads [][]read
	// since is when the argument that selected each candidate began.
	since    []uint64
	byPtr    map[*Value][]int
	byLoc    map[location][]int
	ptrMatch [][]deleteMatch
	locMatch [][]deleteMatch
	seen     map[uintptr]struct{}
	// slices holds every slice walked, children before parents, so that
	// nested slices are rebuilt before the slices containing them.
	slices []*Value
}

// Selection is a value to delete, along with the entries it had been read
// from when it was selected, and when what selected it began to be evaluated.
type Selection struct {
	value *Value
	reads []read
	since uint64
	// items are the items of a slice, in case the slice itself is not part of
	// the data being deleted from.
	items []Selection
}

// Select is SelectSince with a mark from before any reads, for a value
// selected on its own.
func Select(v *Value) ([]Selection, error) {
	return SelectSince(ReadMark{}, v)
}

// SelectSince returns the values to delete for the given value, recording the
// entries each has been read from. A branch gives one selection for each of
// its items. A value held by more than one entry, e.g. after being assigned to
// another key, is deleted from the entry it was most recently read from that
// is part of the data. Select it before reading it again from somewhere else,
// such as when selecting the next value to delete.
// The mark is taken before evaluating what selects the value, such as an
// argument. If that selects the same value more than once, e.g. a spread over
// several entries holding it, it is deleted from each entry read since then.
func SelectSince(mark ReadMark, v *Value) ([]Selection, error) {
	if !v.IsBranch() {
		s, err := selectValue(v, mark.epoch)
		if err != nil {
			return nil, err
		}
		return []Selection{s}, nil
	}
	res := make([]Selection, 0)
	if err := v.rangeSliceUntracked(func(item *Value) error {
		s, err := selectValue(item, mark.epoch)
		if err != nil {
			return err
		}
		res = append(res, s)
		return nil
	}); err != nil {
		return nil, err
	}
	return res, nil
}

func selectValue(v *Value, since uint64) (Selection, error) {
	s := Selection{value: v, reads: v.readHistory(), since: since}
	if !v.IsSlice() {
		return s, nil
	}
	err := v.rangeSliceUntracked(func(item *Value) error {
		s.items = append(s.items, Selection{value: item, reads: item.readHistory(), since: since})
		return nil
	})
	return s, err
}

// DeleteValues removes each of the given values from the map or slice that
// holds it, searching every map and slice within v.
// Values are matched by identity, so each must have been read from v. A value
// held by more than one entry is deleted from the entry it was most recently
// read from. A slice that is not itself part of v, such as the result of a
// filter or a recursive descent, has each of its items deleted instead, as do
// branches. An empty slice read from a map key outside v is an error, as is
// any other value outside v.
// Every value is found before anything is removed, so deleting several
// entries of the same slice, or an entry and one of its children, is safe.
func (v *Value) DeleteValues(targets ...*Value) error {
	selected := make([][]Selection, 0, len(targets))
	for _, t := range targets {
		s, err := Select(t)
		if err != nil {
			return err
		}
		selected = append(selected, s)
	}
	return v.DeleteSelections(selected...)
}

// DeleteSelections is DeleteValues for values selected with Select or
// SelectSince, given as the selections made by each argument.
func (v *Value) DeleteSelections(selected ...[]Selection) error {
	selections := make([]Selection, 0, len(selected))
	// group is the argument that selected each candidate.
	group := make([]int, 0, len(selected))
	for g, sels := range selected {
		for _, s := range sels {
			if s.value == v {
				return ErrDeleteSelf
			}
			selections = append(selections, s)
			group = append(group, g)
		}
	}

	// Candidates are the selected values followed by the items of any that is
	// a slice, in case the slice itself is not part of v.
	d := &valueDeleter{
		candidates: make([]*Value, 0, len(selections)),
		reads:      make([][]read, 0, len(selections)),
		since:      make([]uint64, 0, len(selections)),
		byPtr:      map[*Value][]int{},
		byLoc:      map[location][]int{},
		seen:       map[uintptr]struct{}{},
	}
	add := func(s Selection) {
		d.candidates = append(d.candidates, s.value)
		d.reads = append(d.reads, s.reads)
		d.since = append(d.since, s.since)
	}
	items := make([][]int, len(selections))
	for _, s := range selections {
		add(s)
	}
	for i, s := range selections {
		for _, item := range s.items {
			items[i] = append(items[i], len(d.candidates))
			add(item)
			group = append(group, group[i])
		}
	}
	candidates := d.candidates
	d.ptrMatch = make([][]deleteMatch, len(candidates))
	d.locMatch = make([][]deleteMatch, len(candidates))
	for i, c := range candidates {
		d.byPtr[c] = append(d.byPtr[c], i)
		for _, r := range d.reads[i] {
			d.byLoc[r.loc] = append(d.byLoc[r.loc], i)
		}
	}

	if err := d.walk(v); err != nil {
		return err
	}

	// The values to delete are the selections found in v, and the items of
	// any selected slice that is not. An empty slice last read from a map
	// key, rather than made along the way like a filter result, is a slice in
	// the data outside v, which is an error like any other value outside v.
	// One last read from a list is not, as a list made along the way, such as
	// [..a, ..b], holds the empty results it is spread into.
	toDelete := make([]int, 0, len(candidates))
	for i, s := range selections {
		if len(d.ptrMatch[i]) > 0 || len(d.locMatch[i]) > 0 {
			toDelete = append(toDelete, i)
			continue
		}
		if !s.value.IsSlice() || (len(s.items) == 0 && lastReadFromMap(s.reads)) {
			return ErrDeleteTargetNotFound{Value: s.value}
		}
		toDelete = append(toDelete, items[i]...)
	}
	type perArg struct {
		value *Value
		group int
	}
	counts := map[perArg]int{}
	for _, c := range toDelete {
		counts[perArg{candidates[c], group[c]}]++
	}

	matches := make([]deleteMatch, 0)
	for _, c := range toDelete {
		m := d.matches(c, counts[perArg{candidates[c], group[c]}] > 1)
		if len(m) == 0 {
			return ErrDeleteTargetNotFound{Value: candidates[c]}
		}
		matches = append(matches, m...)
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

// rangeSliceUntracked calls fn for each item of the slice without recording
// it as an entry the items were read from, as the slice is only being looked
// through to select them.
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

// matches returns the entries to delete the candidate from.
// A value stored in the data is matched by identity. Only fall back to the
// entries it was read from when it is not stored anywhere.
// A value held by more than one entry is deleted from the one it was most
// recently read from before it was selected. Reads from lists that are not
// part of v, such as a filter result, are passed over, as they are not found.
// If one argument selected it more than once, e.g. a spread or filter over
// several entries holding it, it is deleted from every entry it was read from
// while that argument was evaluated.
// A recursive descent or search reads each entry it passes over, so if it
// passes over more than one entry holding the value, they can't be told apart.
// If it wasn't read from any of the entries holding it, e.g. because it went
// through more than maxReads lists after being read from one, it is deleted
// from all of them.
func (d *valueDeleter) matches(candidate int, selectedTwice bool) []deleteMatch {
	found := d.ptrMatch[candidate]
	if len(found) == 0 {
		found = d.locMatch[candidate]
	}
	if len(found) <= 1 {
		return found
	}
	reads := d.reads[candidate]
	if selectedTwice {
		// Prefer the entries read while the argument was evaluated. If it
		// was only read from a list made before that, such as one held in a
		// variable, fall back to every entry it was read from.
		for _, since := range []uint64{d.since[candidate], 0} {
			res := make([]deleteMatch, 0, len(found))
			for _, m := range found {
				if readSince(reads, m.loc, since) {
					res = append(res, m)
				}
			}
			if len(res) > 0 {
				return res
			}
		}
		return found
	}
	for i := len(reads) - 1; i >= 0; i-- {
		for _, m := range found {
			if m.loc == reads[i].loc {
				return []deleteMatch{m}
			}
		}
	}
	return found
}

// lastReadFromMap returns true if the last of the reads is of a map entry.
func lastReadFromMap(reads []read) bool {
	return len(reads) > 0 && reads[len(reads)-1].loc.index < 0
}

// readSince returns true if one of the reads is of the given entry, made at or after since.
func readSince(reads []read, loc location, since uint64) bool {
	for _, r := range reads {
		if r.loc == loc && r.epoch >= since {
			return true
		}
	}
	return false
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

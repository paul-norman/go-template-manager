package templateManager

/*
Functions dedicated to organising lists of items.

These all accept slices, arrays and maps (the values of a map are used in the order of its keys) and always return a new slice, 
so the original is never altered.
*/

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"time"
)

var (
	timeType			= reflect.TypeOf(time.Time{})
	reflectValueType	= reflect.TypeOf(reflect.Value{})
)

/*
 func chunk[T any](size int, value []T) ([][]T, error)
Splits a list into smaller lists that each contain up to `size` items.
*/
func chunk(size reflect.Value, value reflect.Value) (reflect.Value, error) {
	sig := "chunk(size int, value any)"

	items, err := listHelperCopy(sig, value)
	if !items.IsValid() {
		return value, err
	}

	size = reflectHelperUnpackInterface(size)
	length, sizeErr := reflectHelperConvertToInt(size)
	if sizeErr != nil || length < 1 {
		err := logError(sig + " size must be a number greater than zero")
		return value, err
	}

	chunks := reflect.MakeSlice(reflect.SliceOf(items.Type()), 0, 0)
	for start := 0; start < items.Len(); start += length {
		end := items.Len()
		if end - start > length {
			end = start + length
		}
		chunks = reflect.Append(chunks, items.Slice3(start, end, end))
	}

	return chunks, nil
}

/*
 func max(values ...any) (any, error)
Returns the largest of any number of values and / or lists of values.
*/
func maximum(values ...reflect.Value) (reflect.Value, error) {
	return limitHelper("max(values ...any)", 1, values)
}

/*
 func min(values ...any) (any, error)
Returns the smallest of any number of values and / or lists of values.
*/
func minimum(values ...reflect.Value) (reflect.Value, error) {
	return limitHelper("min(values ...any)", -1, values)
}

/*
 func reverse[T any](value T) (T, error)
Reverses the order of a list, or the characters of a string.
*/
func reverse(value reflect.Value) (reflect.Value, error) {
	sig := "reverse(value any)"

	if str := reflectHelperUnpackInterface(value); str.Kind() == reflect.String {
		runes := []rune(str.String())
		slices.Reverse(runes)
		return reflect.ValueOf(string(runes)), nil
	}

	items, err := listHelperCopy(sig, value)
	if !items.IsValid() {
		return value, err
	}

	swap := reflect.Swapper(items.Interface())
	for i, j := 0, items.Len() - 1; i < j; i, j = i + 1, j - 1 {
		swap(i, j)
	}

	return items, nil
}

/*
 func shuffle[T any](value []T) ([]T, error)
Places the items of a list in a random order.
*/
func shuffle(value reflect.Value) (reflect.Value, error) {
	sig := "shuffle(value any)"

	items, err := listHelperCopy(sig, value)
	if !items.IsValid() {
		return value, err
	}

	rand.Shuffle(items.Len(), reflect.Swapper(items.Interface()))

	return items, nil
}

/*
Sorts a list from lowest to highest. Text is sorted alphabetically (ignoring case) and empty values are always placed last.
 // Sorts simple values
 sort(value any)

 // Sorts maps or structs using the value that each has for `field`
 sort(field string, value any)
*/
func sortFn(values ...reflect.Value) (reflect.Value, error) {
	sig := "sort(field string, value any)"

	if len(values) < 1 || len(values) > 2 {
		err := logError(sig + " requires 1 or 2 values, %d provided", len(values))
		return reflect.ValueOf([]any{}), err
	}

	value := values[len(values) - 1]
	items, err := listHelperCopy(sig, value)
	if !items.IsValid() {
		return value, err
	}

	type entry struct { item, compare reflect.Value }
	entries := make([]entry, items.Len())
	for i := range entries {
		item := items.Index(i)
		// Copied as the positions within the slice are about to be overwritten
		entries[i].item = reflect.New(item.Type()).Elem()
		entries[i].item.Set(item)
		entries[i].compare = entries[i].item
	}

	if len(values) == 2 {
		field := reflectHelperUnpackInterface(values[0])
		if field.Kind() != reflect.String {
			err := logError(sig + " field must be a string")
			return value, err
		}

		for i := range entries {
			compare, fieldErr := listHelperGetField(entries[i].item, field.String())
			if fieldErr != nil {
				err := logError(sig + " " + fieldErr.Error())
				return value, err
			}
			entries[i].compare = compare
		}
	}

	slices.SortStableFunc(entries, func(a entry, b entry) int { return compareValues(a.compare, b.compare) })
	for i := range entries {
		items.Index(i).Set(entries[i].item)
	}

	return items, nil
}

/*
 func unique[T any](value []T) ([]T, error)
Removes any repeated items from a list. The first of each is kept.
*/
func unique(value reflect.Value) (reflect.Value, error) {
	sig := "unique(value any)"

	items, err := listHelperCopy(sig, value)
	if !items.IsValid() {
		return value, err
	}

	seen	:= make(map[any]bool)
	complex	:= []any{}
	result	:= reflect.MakeSlice(items.Type(), 0, items.Len())

	for i := 0; i < items.Len(); i++ {
		item := items.Index(i).Interface()

		if item == nil || reflect.ValueOf(item).Comparable() {
			if seen[item] {
				continue
			}
			seen[item] = true
		} else {
			if slices.ContainsFunc(complex, func(other any) bool { return reflect.DeepEqual(item, other) }) {
				continue
			}
			complex = append(complex, item)
		}

		result = reflect.Append(result, items.Index(i))
	}

	return result, nil
}

/*
Copies any type of list to a new slice. Returns an invalid value (and possibly an error) if it isn't a list.
*/
func listHelperCopy(sig string, value reflect.Value) (reflect.Value, error) {
	value = listHelperUnpack(value)

	if !value.IsValid() {
		return reflect.Value{}, logError(sig + " value cannot be an untyped nil value")
	}

	switch value.Kind() {
		case reflect.Slice, reflect.Array:
			if value.Type().Elem() == reflectValueType {
				// Created by the `list` function
				items := make([]any, value.Len())
				for i := range items {
					if item := listHelperUnpack(value.Index(i)); item.IsValid() {
						items[i] = item.Interface()
					}
				}
				return reflect.ValueOf(items), nil
			}

			items := reflect.MakeSlice(reflect.SliceOf(value.Type().Elem()), value.Len(), value.Len())
			reflect.Copy(items, value)
			return items, nil
		case reflect.Map:
			keys := value.MapKeys()
			slices.SortStableFunc(keys, compareValues)

			items := reflect.MakeSlice(reflect.SliceOf(value.Type().Elem()), 0, value.Len())
			for _, key := range keys {
				items = reflect.Append(items, value.MapIndex(key))
			}
			return items, nil
	}

	return reflect.Value{}, logError(sig + " can't handle items of type %s", value.Type())
}

/*
Unpacks interfaces along with any values that are still wrapped by the `list` function
*/
func listHelperUnpack(value reflect.Value) reflect.Value {
	value = reflectHelperUnpackInterface(value)
	for value.IsValid() && value.Type() == reflectValueType && value.CanInterface() {
		value = reflectHelperUnpackInterface(value.Interface().(reflect.Value))
	}

	return value
}

/*
Gets a value from a map or struct by name (methods may be used too, as they can in templates).
Maps without the value are treated as being empty, but a struct without it must be a mistake.
*/
func listHelperGetField(item reflect.Value, name string) (reflect.Value, error) {
	item = listHelperUnpack(item)

	if item.IsValid() {
		method := item.MethodByName(name)
		if !method.IsValid() && item.CanAddr() {
			method = item.Addr().MethodByName(name)
		}
		if method.IsValid() && method.Type().NumIn() == 0 && method.Type().NumOut() == 1 {
			if item.Kind() != reflect.Pointer || !item.IsNil() {
				return method.Call(nil)[0], nil
			}
		}
	}

	for item.Kind() == reflect.Pointer {
		item = item.Elem()
	}

	switch item.Kind() {
		case reflect.Invalid:
			return reflect.Value{}, nil
		case reflect.Map:
			if item.Type().Key().Kind() == reflect.String {
				return item.MapIndex(reflect.ValueOf(name).Convert(item.Type().Key())), nil
			}
		case reflect.Struct:
			if field, ok := item.Type().FieldByName(name); ok && field.IsExported() {
				value, err := item.FieldByIndexErr(field.Index)
				if err != nil {
					return reflect.Value{}, nil
				}
				return value, nil
			}
	}

	return reflect.Value{}, fmt.Errorf("items of type %s do not have a value named: %s", item.Type(), name)
}

/*
Performs the logic for the min and max functions. `direction` is 1 to find the largest value or -1 to find the smallest.
*/
func limitHelper(sig string, direction int, values []reflect.Value) (reflect.Value, error) {
	limit := reflect.Value{}

	for _, value := range values {
		value = listHelperUnpack(value)

		switch value.Kind() {
			case reflect.Slice, reflect.Array, reflect.Map:
				items, err := listHelperCopy(sig, value)
				if err != nil || items.Len() == 0 {
					continue
				}
				nested := make([]reflect.Value, items.Len())
				for i := range nested {
					nested[i] = items.Index(i)
				}
				value, err = limitHelper(sig, direction, nested)
				if err != nil {
					return value, err
				}
		}

		// Unset values are ignored
		if value.IsValid() && (!limit.IsValid() || compareValues(value, limit) * direction > 0) {
			limit = value
		}
	}

	if !limit.IsValid() {
		err := logError(sig + " requires at least one value")
		return limit, err
	}

	return limit, nil
}

/*
Determines the order of two values of any type. The result is negative if `value1` is first, and positive if `value2` is first.
Values of different types are grouped together: booleans, numbers, times, strings, anything else and finally empty values.
*/
func compareValues(value1 reflect.Value, value2 reflect.Value) int {
	value1, group1 := compareHelperGroup(value1)
	value2, group2 := compareHelperGroup(value2)

	if group1 != group2 {
		return cmp.Compare(group1, group2)
	}

	switch group1 {
		case 0:
			number1, _ := reflectHelperConvertToInt(value1)
			number2, _ := reflectHelperConvertToInt(value2)
			return cmp.Compare(number1, number2)
		case 1:
			// Large integers can't be accurately represented as floats
			if value1.CanInt() && value2.CanInt() {
				return cmp.Compare(value1.Int(), value2.Int())
			} else if value1.CanUint() && value2.CanUint() {
				return cmp.Compare(value1.Uint(), value2.Uint())
			}
			number1, _ := reflectHelperConvertToFloat64(value1)
			number2, _ := reflectHelperConvertToFloat64(value2)
			return cmp.Compare(number1, number2)
		case 2:
			return value1.Interface().(time.Time).Compare(value2.Interface().(time.Time))
		case 3:
			if order := cmp.Compare(strings.ToLower(value1.String()), strings.ToLower(value2.String())); order != 0 {
				return order
			}
			return cmp.Compare(value1.String(), value2.String())
	}

	return 0
}

/*
Unpacks a value and determines which group of types it belongs to
*/
func compareHelperGroup(value reflect.Value) (reflect.Value, int) {
	value = listHelperUnpack(value)
	for value.Kind() == reflect.Pointer {
		value = listHelperUnpack(value.Elem())
	}

	switch {
		case !value.IsValid():					return value, 5
		case value.Kind() == reflect.Bool:		return value, 0
		case reflectHelperIsNumeric(value):		return value, 1
		case value.Type() == timeType:			return value, 2
		case value.Kind() == reflect.String:	return value, 3
	}

	return value, 4
}

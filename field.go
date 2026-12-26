package kiln

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
)

// Field is an optional, non-null scalar in an input DTO. Get distinguishes
// an omitted property from an explicit false, empty string or zero.
type Field[T ~string | ~int | ~int64 | ~float64 | ~bool] struct {
	value   T
	present bool
}

func (f *Field[T]) UnmarshalJSON(data []byte) error {
	var value *T
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if value == nil {
		return errors.New("expected a non-null field")
	}
	f.value, f.present = *value, true
	return nil
}

func (f Field[T]) Get() (T, bool) { return f.value, f.present }

type optionalField interface{ scalar() (reflect.Value, bool) }

func (f Field[T]) scalar() (reflect.Value, bool) { return reflect.ValueOf(f.value), f.present }

// PositiveID binds an integer path parameter and rejects malformed or zero IDs.
func (c *Context) PositiveID(name string) (int, error) {
	id, err := strconv.Atoi(c.Request.PathValue(name))
	if err != nil || id < 1 {
		return 0, Fail(400, "Invalid "+name)
	}
	return id, nil
}

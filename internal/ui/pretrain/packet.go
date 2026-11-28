package pretrain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"
)

// Packet carries record-local presence information. It is discarded after application.
type Packet struct {
	Time          int64
	Fields        Fields
	SpecialCounts map[string]float64
}

type Fields map[string]json.RawMessage

func (f Fields) Has(name string) bool  { _, ok := f[name]; return ok }
func (f Fields) Null(name string) bool { return bytes.Equal(f[name], []byte("null")) }

type packetField struct {
	name  string
	index []int
}

var packetFields sync.Map // reflect.Type -> []packetField

func fieldsOf(t reflect.Type) []packetField {
	if v, ok := packetFields.Load(t); ok {
		return v.([]packetField)
	}
	var fields []packetField
	for _, field := range reflect.VisibleFields(t) {
		if !field.IsExported() || field.Anonymous {
			continue
		}
		name := strings.Split(field.Tag.Get("json"), ",")[0]
		if name != "" && name != "-" {
			fields = append(fields, packetField{name, field.Index})
		}
	}
	packetFields.Store(t, fields)
	return fields
}

// DecodePacket uses the existing concrete sample types and honors exact JSON names.
// Scratch maps exist only at object boundaries. Numeric arrays take the regular
// JSON decoder fast path unless they contain special values.
func DecodePacket(data []byte, dst any, at int64) (Packet, error) {
	var p Packet
	p.Time = at
	if err := json.Unmarshal(data, &p.Fields); err != nil {
		return p, err
	}
	if p.Fields == nil {
		return p, fmt.Errorf("data must be an object")
	}
	delete(p.Fields, "step") // v1 takes the training step exclusively from the envelope.
	v := reflect.ValueOf(dst).Elem()
	if _, ok := dst.(*ScopeSample); ok {
		for _, name := range []string{"total_steps", "processed_tokens", "target_tokens"} {
			if n, ok := specialNumber(p.Fields[name]); ok {
				if p.SpecialCounts == nil {
					p.SpecialCounts = make(map[string]float64, 3)
				}
				p.SpecialCounts[name] = n
			}
		}
	}
	return p, decodeObject(p.Fields, v, p.SpecialCounts)
}

func specialNumber(raw []byte) (float64, bool) {
	if len(raw) < 5 || raw[0] != '"' {
		return 0, false
	}
	s, err := strconv.Unquote(string(raw))
	if err != nil {
		return 0, false
	}
	switch s {
	case "NaN":
		return math.NaN(), true
	case "+Inf":
		return math.Inf(1), true
	case "-Inf":
		return math.Inf(-1), true
	default:
		return 0, false
	}
}

func decodeObject(fields Fields, v reflect.Value, skip map[string]float64) error {
	if v.Type() == reflect.TypeFor[PetriPrediction]() && (!fields.Has("probability") || fields.Null("probability")) {
		return fmt.Errorf("prediction requires probability")
	}
	for _, field := range fieldsOf(v.Type()) {
		raw, ok := fields[field.name]
		if !ok {
			continue
		}
		if _, ok := skip[field.name]; ok {
			continue
		}
		if err := decodeValue(raw, v.FieldByIndex(field.index)); err != nil {
			return fmt.Errorf("%s: %w", field.name, err)
		}
	}
	return nil
}

func decodeValue(raw []byte, v reflect.Value) error {
	if bytes.Equal(raw, []byte("null")) {
		v.SetZero()
		return nil
	}
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		return decodeValue(raw, v.Elem())
	case reflect.Struct:
		var f Fields
		if err := json.Unmarshal(raw, &f); err != nil {
			return err
		}
		return decodeObject(f, v, nil)
	case reflect.Float64:
		if n, ok := specialNumber(raw); ok {
			v.SetFloat(n)
			return nil
		}
	case reflect.Slice:
		elem := v.Type().Elem().Kind()
		if elem == reflect.Struct || bytes.Contains(raw, []byte{'"'}) || bytes.Contains(raw, []byte("null")) {
			var values []json.RawMessage
			if err := json.Unmarshal(raw, &values); err != nil {
				return err
			}
			v.Set(reflect.MakeSlice(v.Type(), len(values), len(values)))
			for i, item := range values {
				if bytes.Equal(item, []byte("null")) {
					return fmt.Errorf("array element %d cannot be null", i)
				}
				if err := decodeValue(item, v.Index(i)); err != nil {
					return fmt.Errorf("array element %d: %w", i, err)
				}
			}
			return nil
		}
	}
	return json.Unmarshal(raw, v.Addr().Interface())
}

func finite(v float64) bool         { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func finiteReading(v *float64) bool { return v != nil && finite(*v) }

func mergeFields(dst, src any, fields Fields, times []int64, t int64, skip ...string) bool {
	d, s := reflect.ValueOf(dst).Elem(), reflect.ValueOf(src).Elem()
	changed := false
	for i, field := range fieldsOf(d.Type()) {
		skipField := false
		for _, name := range skip {
			skipField = skipField || name == field.name
		}
		if skipField || !fields.Has(field.name) || t < times[i] {
			continue
		}
		d.FieldByIndex(field.index).Set(s.FieldByIndex(field.index))
		times[i] = t
		changed = true
	}
	return changed
}

func fieldTime(dst any, times []int64, name string) int64 {
	for i, f := range fieldsOf(reflect.TypeOf(dst).Elem()) {
		if f.name == name {
			return times[i]
		}
	}
	return 0
}

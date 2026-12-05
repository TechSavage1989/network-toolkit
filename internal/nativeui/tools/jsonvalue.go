package tools

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
)

// jv is a JSON value that keeps object member order, as JavaScript objects
// do (reports render members in the order they were recorded).
type jv = any

// jobj is an ordered JSON object.
type jobj struct {
	keys []string
	vals map[string]jv
}

func (o *jobj) get(k string) (jv, bool) {
	if o == nil {
		return nil, false
	}
	v, ok := o.vals[k]
	return v, ok
}

func (o *jobj) set(k string, v jv) {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
}

func newObj() *jobj { return &jobj{vals: map[string]jv{}} }

// without is a copy of o without the named members.
func (o *jobj) without(names ...string) *jobj {
	out := newObj()
	skip := map[string]bool{}
	for _, n := range names {
		skip[n] = true
	}
	for _, k := range o.keys {
		if !skip[k] {
			out.set(k, o.vals[k])
		}
	}
	return out
}

func (o *jobj) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteByte(':')
		vb, err := json.Marshal(o.vals[k])
		if err != nil {
			return nil, err
		}
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// parseOrdered decodes JSON into nil, bool, float64, string, []jv or *jobj.
func parseOrdered(data []byte) (jv, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	v, err := readValue(d)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("trailing data")
	}
	return v, nil
}

func readValue(d *json.Decoder) (jv, error) {
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch x := t.(type) {
	case json.Delim:
		switch x {
		case '{':
			o := newObj()
			for d.More() {
				kt, err := d.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				v, err := readValue(d)
				if err != nil {
					return nil, err
				}
				o.set(k, v)
			}
			_, err := d.Token()
			return o, err
		case '[':
			arr := []jv{}
			for d.More() {
				v, err := readValue(d)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			_, err := d.Token()
			return arr, err
		}
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		return f, err
	}
	return t, nil
}

// field reads a member of an object value (nil when v is not an object).
func field(v jv, k string) jv {
	if o, ok := v.(*jobj); ok {
		x, _ := o.get(k)
		return x
	}
	return nil
}

func fieldStr(v jv, k string) string {
	s, _ := field(v, k).(string)
	return s
}

func isRecord(v jv) bool { _, ok := v.(*jobj); return ok }

func isPrimitive(v jv) bool {
	switch v.(type) {
	case *jobj, []jv:
		return false
	}
	return true
}

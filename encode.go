package json5

import (
	"encoding"
	"encoding/base64"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Marshaler is the interface implemented by types that can marshal
// themselves into valid JSON5. It matches the shape of encoding/json.Marshaler,
// so types such as time.Time work without conversion.
type Marshaler interface {
	MarshalJSON() ([]byte, error)
}

// MarshalOptions controls the output produced by MarshalWithOptions.
type MarshalOptions struct {
	// Indent is the string written once per nesting level. An empty string
	// produces compact output. Non-empty output uses trailing commas.
	Indent string
	// Backticks renders string values as raw `strings` when they contain no
	// backtick. This is a non-standard extension of this package; keys are
	// never rendered as raw strings.
	Backticks bool
}

var (
	marshalerType  = reflect.TypeOf((*Marshaler)(nil)).Elem()
	rawMessageType = reflect.TypeOf(RawMessage(nil))
)

// Marshal returns the JSON5 encoding of v.
func Marshal(v interface{}) ([]byte, error) {
	return MarshalWithOptions(v, MarshalOptions{})
}

// MarshalIndent is like Marshal but formats the output with the given indent.
func MarshalIndent(v interface{}, indent string) ([]byte, error) {
	return MarshalWithOptions(v, MarshalOptions{Indent: indent})
}

// MarshalWithOptions returns the JSON5 encoding of v using opts.
func MarshalWithOptions(v interface{}, opts MarshalOptions) ([]byte, error) {
	e := &encodeState{opts: opts}
	if err := e.encodeValue(reflect.ValueOf(v), 0); err != nil {
		return nil, err
	}
	return append([]byte(nil), e.buf...), nil
}

type encodeState struct {
	buf     []byte
	opts    MarshalOptions
	ptrSeen map[ptrKey]struct{}
}

type ptrKey struct {
	typ reflect.Type
	ptr uintptr
}

func (e *encodeState) encodeValue(rv reflect.Value, depth int) error {
	if !rv.IsValid() {
		e.buf = append(e.buf, "null"...)
		return nil
	}
	for rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			e.buf = append(e.buf, "null"...)
			return nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Ptr && rv.IsNil() {
		e.buf = append(e.buf, "null"...)
		return nil
	}
	if m, ok := marshalerFor(rv); ok {
		b, err := m.MarshalJSON()
		if err != nil {
			return fmt.Errorf("json5: error calling MarshalJSON for type %s: %w", rv.Type(), err)
		}
		if err := checkValid(b, new(scanner)); err != nil {
			return fmt.Errorf("json5: MarshalJSON returned invalid JSON5 for type %s: %w", rv.Type(), err)
		}
		e.buf = append(e.buf, b...)
		return nil
	}
	if rv.CanInterface() && rv.Type() == numberType {
		return e.encodeNumber(rv.String(), false)
	}
	if rv.CanInterface() && rv.Type() == rawMessageType {
		if rv.Len() == 0 {
			e.buf = append(e.buf, "null"...)
			return nil
		}
		b := rv.Bytes()
		if err := checkValid(b, new(scanner)); err != nil {
			return fmt.Errorf("json5: RawMessage is not valid JSON5: %w", err)
		}
		e.buf = append(e.buf, b...)
		return nil
	}

	switch rv.Kind() {
	case reflect.Ptr:
		key := ptrKey{typ: rv.Type(), ptr: rv.Pointer()}
		if err := e.pushPtr(key); err != nil {
			return err
		}
		err := e.encodeValue(rv.Elem(), depth)
		e.popPtr(key)
		return err
	case reflect.Bool:
		e.buf = strconv.AppendBool(e.buf, rv.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		e.buf = strconv.AppendInt(e.buf, rv.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		e.buf = strconv.AppendUint(e.buf, rv.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		return e.encodeFloat(rv.Float(), rv.Type().Bits(), false)
	case reflect.String:
		e.buf = appendJSON5String(e.buf, rv.String(), e.opts.Backticks)
	case reflect.Slice:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			if rv.IsNil() {
				e.buf = append(e.buf, "null"...)
				return nil
			}
			e.buf = appendJSON5String(e.buf, base64.StdEncoding.EncodeToString(rv.Bytes()), e.opts.Backticks)
			return nil
		}
		return e.encodeSlice(rv, depth)
	case reflect.Array:
		return e.encodeArray(rv, depth)
	case reflect.Map:
		return e.encodeMap(rv, depth)
	case reflect.Struct:
		return e.encodeStruct(rv, depth)
	default:
		return fmt.Errorf("json5: unsupported type: %s", rv.Type())
	}
	return nil
}

func marshalerFor(rv reflect.Value) (Marshaler, bool) {
	if rv.Kind() == reflect.Ptr && rv.IsNil() {
		return nil, false
	}
	if rv.CanInterface() && rv.Type().Implements(marshalerType) {
		return rv.Interface().(Marshaler), true
	}
	if rv.Kind() != reflect.Ptr && rv.CanAddr() && rv.Addr().CanInterface() && rv.Addr().Type().Implements(marshalerType) {
		return rv.Addr().Interface().(Marshaler), true
	}
	return nil, false
}

func (e *encodeState) encodeNumber(num string, quoted bool) error {
	if num == "" || !isValidNumber(num) {
		return fmt.Errorf("json5: invalid number literal %q", num)
	}
	if quoted {
		e.buf = appendQuotedText(e.buf, num)
	} else {
		e.buf = append(e.buf, num...)
	}
	return nil
}

func (e *encodeState) encodeFloat(f float64, bits int, quoted bool) error {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		if quoted {
			return fmt.Errorf("json5: unsupported value: %v", f)
		}
		switch {
		case math.IsNaN(f):
			e.buf = append(e.buf, "NaN"...)
		case f > 0:
			e.buf = append(e.buf, "Infinity"...)
		default:
			e.buf = append(e.buf, "-Infinity"...)
		}
		return nil
	}
	b := appendFloat(nil, f, bits)
	if quoted {
		e.buf = appendQuotedText(e.buf, string(b))
	} else {
		e.buf = append(e.buf, b...)
	}
	return nil
}

func appendFloat(dst []byte, f float64, bits int) []byte {
	abs := math.Abs(f)
	format := byte('f')
	if abs != 0 {
		if bits == 64 && (abs < 1e-6 || abs >= 1e21) || bits == 32 && (float32(abs) < 1e-6 || float32(abs) >= 1e21) {
			format = 'e'
		}
	}
	dst = strconv.AppendFloat(dst, f, format, -1, bits)
	if format == 'e' {
		n := len(dst)
		if n >= 4 && dst[n-4] == 'e' && dst[n-3] == '-' && dst[n-2] == '0' {
			dst[n-2] = dst[n-1]
			dst = dst[:n-1]
		}
	}
	return dst
}

func (e *encodeState) encodeQuoted(rv reflect.Value) error {
	for rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			e.buf = append(e.buf, "null"...)
			return nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			e.buf = append(e.buf, "null"...)
			return nil
		}
		return e.encodeQuoted(rv.Elem())
	}
	if rv.CanInterface() && rv.Type() == numberType {
		return e.encodeNumber(rv.String(), true)
	}
	switch rv.Kind() {
	case reflect.Bool:
		e.buf = appendQuotedText(e.buf, strconv.FormatBool(rv.Bool()))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		e.buf = appendQuotedText(e.buf, strconv.FormatInt(rv.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		e.buf = appendQuotedText(e.buf, strconv.FormatUint(rv.Uint(), 10))
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Errorf("json5: unsupported value: %v", f)
		}
		e.buf = appendQuotedText(e.buf, string(appendFloat(nil, f, rv.Type().Bits())))
	case reflect.String:
		inner := appendQuotedText(nil, rv.String())
		e.buf = appendQuotedText(e.buf, string(inner))
	default:
		return fmt.Errorf("json5: unsupported type for ,string option: %s", rv.Type())
	}
	return nil
}

func (e *encodeState) encodeStruct(rv reflect.Value, depth int) error {
	fields := cachedTypeFields(rv.Type())
	e.buf = append(e.buf, '{')
	written := 0
	for _, f := range fields {
		fv, ok := fieldByIndex(rv, f.index)
		if !ok {
			continue
		}
		if f.omitEmpty && isEmptyValue(fv) {
			continue
		}
		if written > 0 && e.opts.Indent == "" {
			e.buf = append(e.buf, ',')
		}
		if e.opts.Indent != "" {
			e.buf = append(e.buf, '\n')
			e.appendIndent(depth + 1)
		}
		e.appendKey(f.name)
		if e.opts.Indent != "" {
			e.buf = append(e.buf, ':', ' ')
		} else {
			e.buf = append(e.buf, ':')
		}
		if f.quoted {
			if err := e.encodeQuoted(fv); err != nil {
				return err
			}
		} else if err := e.encodeValue(fv, depth+1); err != nil {
			return err
		}
		written++
		if e.opts.Indent != "" {
			e.buf = append(e.buf, ',')
		}
	}
	if written == 0 {
		e.buf = append(e.buf, '}')
		return nil
	}
	if e.opts.Indent != "" {
		e.buf = append(e.buf, '\n')
		e.appendIndent(depth)
	}
	e.buf = append(e.buf, '}')
	return nil
}

func (e *encodeState) encodeSlice(rv reflect.Value, depth int) error {
	if rv.IsNil() {
		e.buf = append(e.buf, "null"...)
		return nil
	}
	key := ptrKey{typ: rv.Type(), ptr: rv.Pointer()}
	if err := e.pushPtr(key); err != nil {
		return err
	}
	err := e.encodeArray(rv, depth)
	e.popPtr(key)
	return err
}

func (e *encodeState) encodeArray(rv reflect.Value, depth int) error {
	n := rv.Len()
	e.buf = append(e.buf, '[')
	for i := 0; i < n; i++ {
		if i > 0 && e.opts.Indent == "" {
			e.buf = append(e.buf, ',')
		}
		if e.opts.Indent != "" {
			e.buf = append(e.buf, '\n')
			e.appendIndent(depth + 1)
		}
		if err := e.encodeValue(rv.Index(i), depth+1); err != nil {
			return err
		}
		if e.opts.Indent != "" {
			e.buf = append(e.buf, ',')
		}
	}
	if n == 0 {
		e.buf = append(e.buf, ']')
		return nil
	}
	if e.opts.Indent != "" {
		e.buf = append(e.buf, '\n')
		e.appendIndent(depth)
	}
	e.buf = append(e.buf, ']')
	return nil
}

type mapEntry struct {
	name  string
	value reflect.Value
}

func (e *encodeState) encodeMap(rv reflect.Value, depth int) error {
	if rv.IsNil() {
		e.buf = append(e.buf, "null"...)
		return nil
	}
	key := ptrKey{typ: rv.Type(), ptr: rv.Pointer()}
	if err := e.pushPtr(key); err != nil {
		return err
	}
	defer e.popPtr(key)

	entries := make([]mapEntry, 0, rv.Len())
	iter := rv.MapRange()
	for iter.Next() {
		name, ok, err := mapKeyString(iter.Key())
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("json5: unsupported map key type: %s", rv.Type().Key())
		}
		entries = append(entries, mapEntry{name: name, value: iter.Value()})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })

	e.buf = append(e.buf, '{')
	for i, ent := range entries {
		if i > 0 && e.opts.Indent == "" {
			e.buf = append(e.buf, ',')
		}
		if e.opts.Indent != "" {
			e.buf = append(e.buf, '\n')
			e.appendIndent(depth + 1)
		}
		e.appendKey(ent.name)
		if e.opts.Indent != "" {
			e.buf = append(e.buf, ':', ' ')
		} else {
			e.buf = append(e.buf, ':')
		}
		if err := e.encodeValue(ent.value, depth+1); err != nil {
			return err
		}
		if e.opts.Indent != "" {
			e.buf = append(e.buf, ',')
		}
	}
	if len(entries) == 0 {
		e.buf = append(e.buf, '}')
		return nil
	}
	if e.opts.Indent != "" {
		e.buf = append(e.buf, '\n')
		e.appendIndent(depth)
	}
	e.buf = append(e.buf, '}')
	return nil
}

func mapKeyString(k reflect.Value) (string, bool, error) {
	if k.Kind() == reflect.Ptr && k.IsNil() {
		return "", false, fmt.Errorf("json5: unsupported map key type: %s", k.Type())
	}
	if k.Kind() == reflect.String {
		return k.String(), true, nil
	}
	if k.CanInterface() {
		if tm, ok := k.Interface().(encoding.TextMarshaler); ok {
			b, err := tm.MarshalText()
			return string(b), true, err
		}
	}
	if k.Kind() != reflect.Ptr {
		addr := reflect.New(k.Type())
		addr.Elem().Set(k)
		if tm, ok := addr.Interface().(encoding.TextMarshaler); ok {
			b, err := tm.MarshalText()
			return string(b), true, err
		}
	}
	return "", false, nil
}

func (e *encodeState) appendKey(name string) {
	if isValidIdentifierName(name) {
		e.buf = append(e.buf, name...)
		return
	}
	e.buf = appendJSON5String(e.buf, name, false)
}

func (e *encodeState) appendIndent(depth int) {
	for i := 0; i < depth; i++ {
		e.buf = append(e.buf, e.opts.Indent...)
	}
}

func (e *encodeState) pushPtr(key ptrKey) error {
	if key.ptr == 0 {
		return nil
	}
	if e.ptrSeen == nil {
		e.ptrSeen = make(map[ptrKey]struct{})
	}
	if _, ok := e.ptrSeen[key]; ok {
		return fmt.Errorf("json5: unsupported value: encountered a cycle via %s", key.typ)
	}
	e.ptrSeen[key] = struct{}{}
	return nil
}

func (e *encodeState) popPtr(key ptrKey) {
	if key.ptr == 0 {
		return
	}
	delete(e.ptrSeen, key)
}

func fieldByIndex(v reflect.Value, index []int) (reflect.Value, bool) {
	for i, x := range index {
		if i > 0 {
			for v.Kind() == reflect.Ptr {
				if v.IsNil() {
					return reflect.Value{}, false
				}
				v = v.Elem()
			}
		}
		v = v.Field(x)
	}
	return v, true
}

func isEmptyValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Interface, reflect.Ptr:
		return v.IsNil()
	}
	return false
}

func appendJSON5String(dst []byte, s string, allowBacktick bool) []byte {
	if allowBacktick && !strings.ContainsRune(s, '`') {
		dst = append(dst, '`')
		dst = appendRepairedUTF8(dst, s)
		return append(dst, '`')
	}
	quote := byte('"')
	if strings.Count(s, "'") < strings.Count(s, `"`) {
		quote = '\''
	}
	return appendQuotedString(dst, s, quote)
}

func appendQuotedText(dst []byte, s string) []byte {
	return appendQuotedString(dst, s, '"')
}

func appendQuotedString(dst []byte, s string, quote byte) []byte {
	dst = append(dst, quote)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			r = '�'
			size = 1
		}
		i += size
		switch r {
		case '\\':
			dst = append(dst, '\\', '\\')
		case '\n':
			dst = append(dst, '\\', 'n')
		case '\r':
			dst = append(dst, '\\', 'r')
		case '\t':
			dst = append(dst, '\\', 't')
		case '\b':
			dst = append(dst, '\\', 'b')
		case '\f':
			dst = append(dst, '\\', 'f')
		default:
			if r == rune(quote) {
				dst = append(dst, '\\', quote)
			} else if r < 0x20 || r == 0x2028 || r == 0x2029 {
				dst = append(dst, '\\', 'u', hex[(r>>12)&0xF], hex[(r>>8)&0xF], hex[(r>>4)&0xF], hex[r&0xF])
			} else {
				dst = utf8.AppendRune(dst, r)
			}
		}
	}
	return append(dst, quote)
}

func appendRepairedUTF8(dst []byte, s string) []byte {
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			r = '�'
		}
		dst = utf8.AppendRune(dst, r)
		i += size
	}
	return dst
}

func isValidIdentifierName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 {
			if !isIdentifierStart(r) {
				return false
			}
			continue
		}
		if !isIdentifierPart(r) {
			return false
		}
	}
	return true
}

func isIdentifierStart(r rune) bool {
	return r == '$' || r == '_' || unicode.IsLetter(r) || unicode.In(r, unicode.Nl)
}

func isIdentifierPart(r rune) bool {
	return r == '$' || r == '_' || r == 0x200C || r == 0x200D ||
		unicode.IsLetter(r) || unicode.IsDigit(r) ||
		unicode.In(r, unicode.Mn, unicode.Mc, unicode.Nd, unicode.Pc, unicode.Nl)
}

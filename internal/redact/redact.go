// Package redact implements fail-closed secret-value detection over arbitrary
// Go values using only the Go standard library.
package redact

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
)

const (
	maxWalkDepth  = 32
	maxWalkVisits = 1024
)

type walkState struct {
	visits     int
	seen       map[uintptr]struct{}
	seenSlices map[uintptr]int
}

// ContainsLeaf reports whether haystack contains any raw leaf (or map key,
// encoded byte representation, numeric value, or stringer output) reachable
// from value.
//
// Fail-closed: if value exceeds maxWalkDepth or maxWalkVisits, ContainsLeaf
// returns true so callers redact the message rather than risking disclosure.
func ContainsLeaf(value any, haystack string) bool {
	if haystack == "" {
		return false
	}
	if value == nil {
		return strings.Contains(haystack, "null") || strings.Contains(haystack, "<nil>")
	}
	st := &walkState{
		seen:       make(map[uintptr]struct{}),
		seenSlices: make(map[uintptr]int),
	}
	return st.walkValue(reflect.ValueOf(value), haystack, 0)
}

func (st *walkState) walkValue(rv reflect.Value, haystack string, depth int) bool {
	if depth > maxWalkDepth || st.visits >= maxWalkVisits {
		// Fail closed on deep or large object graphs.
		return true
	}
	st.visits++

	if !rv.IsValid() {
		return strings.Contains(haystack, "null") || strings.Contains(haystack, "<nil>")
	}

	// Check concrete fmt.Stringer safely without panicking on typed nil pointers.
	if rv.CanInterface() && !isNilRef(rv) {
		val := rv.Interface()
		if num, ok := val.(json.Number); ok {
			s := num.String()
			return s != "" && strings.Contains(haystack, s)
		}
		if s, ok := safeStringer(val); ok && s != "" && strings.Contains(haystack, s) {
			return true
		}
	}

	switch rv.Kind() {
	case reflect.String:
		return containsString(rv.String(), haystack)
	case reflect.Bool:
		return strings.Contains(haystack, strconv.FormatBool(rv.Bool()))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		s := strconv.FormatInt(rv.Int(), 10)
		return strings.Contains(haystack, s)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		s := strconv.FormatUint(rv.Uint(), 10)
		return strings.Contains(haystack, s)
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return strings.Contains(haystack, "NaN") || strings.Contains(haystack, "Inf")
		}
		bits := rv.Type().Bits()
		if strings.Contains(haystack, strconv.FormatFloat(f, 'f', -1, bits)) {
			return true
		}
		return strings.Contains(haystack, strconv.FormatFloat(f, 'g', -1, bits))
	case reflect.Slice:
		if rv.IsNil() {
			return false
		}
		if rv.Len() > 0 && !st.markSeenSlice(rv.Pointer(), rv.Len()) {
			return false
		}
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			b := extractBytes(rv)
			return containsBytes(b, haystack)
		}
		for i := range rv.Len() {
			if st.walkValue(rv.Index(i), haystack, depth+1) {
				return true
			}
		}
		return false
	case reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			b := extractBytes(rv)
			return containsBytes(b, haystack)
		}
		for i := range rv.Len() {
			if st.walkValue(rv.Index(i), haystack, depth+1) {
				return true
			}
		}
		return false
	case reflect.Map:
		if rv.IsNil() {
			return false
		}
		if !st.markSeen(rv.Pointer()) {
			return false
		}
		iter := rv.MapRange()
		for iter.Next() {
			// Walk BOTH map keys and map values so credential-bearing keys never leak.
			if st.walkValue(iter.Key(), haystack, depth+1) {
				return true
			}
			if st.walkValue(iter.Value(), haystack, depth+1) {
				return true
			}
		}
		return false
	case reflect.Struct:
		// Walk ALL fields, including unexported fields, via reflect.Value methods.
		for i := range rv.NumField() {
			if st.walkValue(rv.Field(i), haystack, depth+1) {
				return true
			}
		}
		return false
	case reflect.Pointer:
		if rv.IsNil() {
			return strings.Contains(haystack, "null") || strings.Contains(haystack, "<nil>")
		}
		if !st.markSeen(rv.Pointer()) {
			return false
		}
		return st.walkValue(rv.Elem(), haystack, depth+1)
	case reflect.Interface:
		if rv.IsNil() {
			return strings.Contains(haystack, "null") || strings.Contains(haystack, "<nil>")
		}
		return st.walkValue(rv.Elem(), haystack, depth+1)
	}
	return false
}

func (st *walkState) markSeen(ptr uintptr) bool {
	if ptr == 0 {
		return true
	}
	if _, exists := st.seen[ptr]; exists {
		return false
	}
	st.seen[ptr] = struct{}{}
	return true
}

func (st *walkState) markSeenSlice(ptr uintptr, length int) bool {
	if ptr == 0 {
		return true
	}
	if prevLen, exists := st.seenSlices[ptr]; exists && length <= prevLen {
		return false
	}
	st.seenSlices[ptr] = length
	return true
}

func isNilRef(rv reflect.Value) bool {
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map, reflect.Func, reflect.Chan:
		return rv.IsNil()
	default:
		return false
	}
}

func safeStringer(val any) (out string, ok bool) {
	s, isStringer := val.(fmt.Stringer)
	if !isStringer {
		return "", false
	}
	defer func() {
		if recover() != nil {
			out = ""
			ok = false
		}
	}()
	return s.String(), true
}

func extractBytes(rv reflect.Value) []byte {
	n := rv.Len()
	b := make([]byte, n)
	for i := range n {
		b[i] = byte(rv.Index(i).Uint())
	}
	return b
}

func containsString(s, haystack string) bool {
	if s == "" {
		return false
	}
	if strings.Contains(haystack, s) {
		return true
	}
	if strings.Contains(haystack, strconv.Quote(s)) {
		return true
	}
	trimmed := strings.TrimSpace(s)
	if trimmed != "" && (strings.Contains(haystack, trimmed) || strings.Contains(haystack, strconv.Quote(trimmed))) {
		return true
	}
	return false
}

func containsBytes(b []byte, haystack string) bool {
	if len(b) == 0 {
		return false
	}
	if containsString(string(b), haystack) {
		return true
	}
	if strings.Contains(haystack, fmt.Sprint(b)) || strings.Contains(haystack, fmt.Sprintf("%#v", b)) {
		return true
	}
	hexLower := hex.EncodeToString(b)
	if strings.Contains(haystack, hexLower) || strings.Contains(haystack, strings.ToUpper(hexLower)) {
		return true
	}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		if s := enc.EncodeToString(b); s != "" && strings.Contains(haystack, s) {
			return true
		}
	}
	return false
}

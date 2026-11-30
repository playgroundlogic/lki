package quill

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

// Entry identity (Chapter 10.2).
//
// The reference emitter content-addresses an entry as
//
//	entry_id = "sha256:" + hex(SHA-256(canonical JSON of the entry without entry_id))
//
// The canonical JSON follows RFC 8785 (JSON Canonicalization Scheme):
//   - object members sorted by key, compared as UTF-16 code units
//   - no insignificant whitespace
//   - strings escape only '"', '\', and U+0000–U+001F (\b \t \n \f \r
//     short forms, otherwise \u00xx); everything else, including '<', '>',
//     '&', U+2028 and U+2029, is emitted literally as UTF-8
//   - numbers in the shortest round-trip form encoding/json produces
//     (ECMAScript formatting for floating-point values)
//
// Format v0.2 §10.2 specifies a canonical YAML form. The reference
// implementation uses canonical JSON instead (JSON is also valid YAML 1.2).
// The deviation is recorded as a v0.3 finding. Test vectors live in
// testdata/entry_id_vectors.json.

// EntryID returns the content address of e, ignoring any entry_id it
// already carries.
func EntryID(e *Entry) (string, error) {
	body, err := CanonicalBody(e)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return fmt.Sprintf("sha256:%x", sum), nil
}

// VerifyEntryID reports an error if e's entry_id is not its content address.
func VerifyEntryID(e *Entry) error {
	want, err := EntryID(e)
	if err != nil {
		return err
	}
	if e.EntryID != want {
		return fmt.Errorf("entry_id mismatch: entry has %q, content hashes to %q", e.EntryID, want)
	}
	return nil
}

// CanonicalBody returns the canonical JSON bytes that EntryID hashes: the
// entry's fields, excluding entry_id.
func CanonicalBody(e *Entry) ([]byte, error) {
	raw, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("entry did not encode as a JSON object")
	}
	delete(m, "entry_id")
	var buf bytes.Buffer
	if err := writeCanonical(&buf, m); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeCanonical(buf *bytes.Buffer, v any) error {
	switch val := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		buf.WriteString(strconv.FormatBool(val))
	case json.Number:
		buf.WriteString(val.String())
	case string:
		writeCanonicalString(buf, val)
	case []any:
		buf.WriteByte('[')
		for i, item := range val {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonical(buf, item); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return lessUTF16(keys[i], keys[j]) })
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeCanonicalString(buf, k)
			buf.WriteByte(':')
			if err := writeCanonical(buf, val[k]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	default:
		return fmt.Errorf("canonical JSON: unsupported type %T", v)
	}
	return nil
}

func writeCanonicalString(buf *bytes.Buffer, s string) {
	buf.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\t':
			buf.WriteString(`\t`)
		case '\n':
			buf.WriteString(`\n`)
		case '\f':
			buf.WriteString(`\f`)
		case '\r':
			buf.WriteString(`\r`)
		default:
			if r < 0x20 {
				fmt.Fprintf(buf, `\u%04x`, r)
			} else {
				var b [utf8.UTFMax]byte
				n := utf8.EncodeRune(b[:], r)
				buf.Write(b[:n])
			}
		}
	}
	buf.WriteByte('"')
}

// lessUTF16 orders strings by their UTF-16 code units, as RFC 8785 requires.
func lessUTF16(a, b string) bool {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return ua[i] < ub[i]
		}
	}
	return len(ua) < len(ub)
}

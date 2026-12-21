// SPDX-License-Identifier: Apache-2.0

package scope

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

// Canonical writes a JSON document in the form of RFC 8785 (JCS): no whitespace, object keys in UTF-16 code-unit
// order, strings with only " \ and control characters escaped. A scope holds names, times and integers, so a number
// must be an integer of at most 2^53-1 in magnitude, written without a fraction or exponent; anything else is refused
// rather than written in a form that might differ from another JCS encoder's. A duplicate key is refused too.
func Canonical(raw []byte) ([]byte, error) {
	// The decoder turns invalid UTF-8 and a lone surrogate escape into U+FFFD without a word, so two different
	// documents would share one canonical form: both are refused here, before it reads them (RFC 8785 / I-JSON).
	if !utf8.Valid(raw) {
		return nil, errors.New("the document is not valid UTF-8")
	}
	if err := checkSurrogates(raw); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out bytes.Buffer
	if err := canonValue(dec, &out); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("text after the JSON document")
	}
	return out.Bytes(), nil
}

// Digest is "sha256:" and the hex SHA-256 of the canonical form of the document without its top-level "digest" field:
// the digest a scope carries is over everything else in it.
func Digest(raw []byte) (string, error) {
	c, err := Canonical(raw)
	if err != nil {
		return "", err
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(c, &top); err != nil {
		return "", errors.New("the scope is not a JSON object")
	}
	delete(top, "digest")
	b, err := json.Marshal(top)
	if err != nil {
		return "", err
	}
	if c, err = Canonical(b); err != nil {
		return "", err
	}
	sum := sha256.Sum256(c)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

var reInt = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

// checkSurrogates refuses a \u escape of a lone surrogate in a JSON string: a high one (D800-DBFF) not followed at once
// by a \u escape of a low one (DC00-DFFF), or a low one on its own. An escaped backslash (\\u…) is text, not an escape.
func checkSurrogates(raw []byte) error {
	hex4 := func(i int) (int, bool) {
		if i+4 > len(raw) {
			return 0, false
		}
		n, err := strconv.ParseUint(string(raw[i:i+4]), 16, 32)
		return int(n), err == nil
	}
	inString := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if !inString {
			if c == '"' {
				inString = true
			}
			continue
		}
		switch c {
		case '"':
			inString = false
		case '\\':
			if i+1 >= len(raw) {
				return nil // the decoder refuses the cut string
			}
			if raw[i+1] != 'u' {
				i++ // \" \\ \n …: one escaped character
				continue
			}
			u, ok := hex4(i + 2)
			if !ok {
				return nil // not a valid escape: the decoder refuses it
			}
			switch {
			case u >= 0xD800 && u <= 0xDBFF:
				low, okLow := 0, false
				if i+7 < len(raw) && raw[i+6] == '\\' && raw[i+7] == 'u' {
					low, okLow = hex4(i + 8)
				}
				if !okLow || low < 0xDC00 || low > 0xDFFF {
					return fmt.Errorf("a lone surrogate \\u%04x in a string", u)
				}
				i += 11 // both escapes
			case u >= 0xDC00 && u <= 0xDFFF:
				return fmt.Errorf("a lone surrogate \\u%04x in a string", u)
			default:
				i += 5
			}
		}
	}
	return nil
}

func canonValue(dec *json.Decoder, out *bytes.Buffer) error {
	tok, err := dec.Token()
	if err != nil {
		return fmt.Errorf("not valid JSON: %v", err)
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			return canonObject(dec, out)
		case '[':
			out.WriteByte('[')
			for i := 0; dec.More(); i++ {
				if i > 0 {
					out.WriteByte(',')
				}
				if err := canonValue(dec, out); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil {
				return fmt.Errorf("not valid JSON: %v", err)
			}
			out.WriteByte(']')
			return nil
		}
		return fmt.Errorf("not valid JSON: unexpected %v", t)
	case string:
		return canonString(t, out)
	case json.Number:
		s := t.String()
		if !reInt.MatchString(s) {
			return fmt.Errorf("the number %s is not an integer written plainly", s)
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n > 1<<53-1 || n < -(1<<53-1) {
			return fmt.Errorf("the number %s is larger than 2^53-1", s)
		}
		out.WriteString(strconv.FormatInt(n, 10))
		return nil
	case bool:
		out.WriteString(strconv.FormatBool(t))
		return nil
	case nil:
		out.WriteString("null")
		return nil
	}
	return fmt.Errorf("not valid JSON: unexpected token %v", tok)
}

func canonObject(dec *json.Decoder, out *bytes.Buffer) error {
	members := map[string][]byte{}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return fmt.Errorf("not valid JSON: %v", err)
		}
		k, ok := tok.(string)
		if !ok {
			return errors.New("not valid JSON: a key is not a string")
		}
		if _, dup := members[k]; dup {
			return fmt.Errorf("the key %q appears twice in one object", k)
		}
		var v bytes.Buffer
		if err := canonValue(dec, &v); err != nil {
			return err
		}
		members[k] = v.Bytes()
		keys = append(keys, k)
	}
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("not valid JSON: %v", err)
	}
	sort.Slice(keys, func(i, j int) bool { return utf16Less(keys[i], keys[j]) })
	out.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			out.WriteByte(',')
		}
		if err := canonString(k, out); err != nil {
			return err
		}
		out.WriteByte(':')
		out.Write(members[k])
	}
	out.WriteByte('}')
	return nil
}

func utf16Less(a, b string) bool {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return ua[i] < ub[i]
		}
	}
	return len(ua) < len(ub)
}

func canonString(s string, out *bytes.Buffer) error {
	if !utf8.ValidString(s) {
		return errors.New("a string is not valid UTF-8")
	}
	out.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(out, `\u%04x`, r)
			} else {
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('"')
	return nil
}

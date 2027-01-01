package exportcheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// decodeStrict decodes data into v and refuses anything a second JSON reader
// might understand differently: a key that appears twice in one object, a
// field this program does not know, nesting deeper than any export file
// uses, and data after the document.
func decodeStrict(data []byte, v any) error {
	if err := checkShape(data); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("not in the expected form: %w", err)
	}
	return nil
}

const maxJSONDepth = 16

// checkShape walks the tokens once, looking for duplicate keys, excessive
// depth and trailing data.
func checkShape(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	type frame struct {
		object  bool
		keys    map[string]bool
		wantKey bool
	}
	var stack []*frame
	seenValue := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errors.New("not valid JSON")
		}
		if len(stack) == 0 && seenValue {
			return errors.New("extra data after the JSON document")
		}
		top := (*frame)(nil)
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}
		if d, ok := tok.(json.Delim); ok {
			switch d {
			case '{', '[':
				if top != nil && top.object {
					top.wantKey = true
				}
				if len(stack) >= maxJSONDepth {
					return errors.New("nested more deeply than any export file is")
				}
				stack = append(stack, &frame{object: d == '{', keys: map[string]bool{}, wantKey: true})
			case '}', ']':
				stack = stack[:len(stack)-1]
				if len(stack) == 0 {
					seenValue = true
				}
			}
			continue
		}
		if top == nil {
			seenValue = true
			continue
		}
		if top.object {
			if top.wantKey {
				key, _ := tok.(string)
				// Compared without regard to case, because this program's
				// decoder matches field names that way and another reader
				// may not.
				folded := strings.ToLower(key)
				if top.keys[folded] {
					return fmt.Errorf("the key %q appears twice in one object", clean(key, 60))
				}
				top.keys[folded] = true
				top.wantKey = false
			} else {
				top.wantKey = true
			}
		}
	}
	if len(stack) != 0 || !seenValue {
		return errors.New("not valid JSON")
	}
	return nil
}

package input

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
)

func MakeInputFile(skeleton any, path string, force bool) error {
	jsonData, err := json.MarshalIndent(skeleton, "", "  ")
	if err != nil {
		return fmt.Errorf("encode input file %q: %w", path, err)
	}
	jsonData = append(jsonData, '\n')

	flags := os.O_CREATE | os.O_WRONLY
	if force {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_EXCL
	}

	file, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return fmt.Errorf("create input file %q: %w", path, err)
	}

	written, err := file.Write(jsonData)
	if err == nil && written != len(jsonData) {
		err = io.ErrShortWrite
	}
	if err != nil {
		_ = file.Close()
		return fmt.Errorf("write input file %q: %w", path, err)
	}

	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync input file %q: %w", path, err)
	}

	if err := file.Close(); err != nil {
		return fmt.Errorf("close input file %q: %w", path, err)
	}

	return nil
}

func ReadInputFile(v any, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open input file %q: %w", path, err)
	}
	defer file.Close()

	decoder := json.NewDecoder(file)
	var document json.RawMessage
	if err := decoder.Decode(&document); err != nil {
		return fmt.Errorf("decode input file %q: %w", path, err)
	}
	if err := decodeInputObject(document, v); err != nil {
		return fmt.Errorf("decode input file %q: %w", path, err)
	}

	var extra any
	err = decoder.Decode(&extra)
	if err == nil {
		return fmt.Errorf("decode input file %q: expected exactly one JSON document", path)
	}
	if err != io.EOF {
		return fmt.Errorf("decode input file %q: %w", path, err)
	}

	return nil
}

func decodeInputObject(document json.RawMessage, v any) error {
	keys := json.NewDecoder(bytes.NewReader(document))
	keys.UseNumber()
	opening, err := keys.Token()
	if err != nil {
		return err
	}
	if opening != json.Delim('{') {
		return errors.New("expected a JSON object")
	}

	seen := make(map[string]bool)
	var value json.RawMessage
	for keys.More() {
		token, err := keys.Token()
		if err != nil {
			return err
		}
		name := token.(string)
		folded := strings.Map(foldInputRune, name)
		if seen[folded] {
			return fmt.Errorf("duplicate key %q", name)
		}
		seen[folded] = true
		if err := keys.Decode(&value); err != nil {
			return err
		}
	}

	decoder := json.NewDecoder(bytes.NewReader(document))
	decoder.DisallowUnknownFields()
	return decoder.Decode(v)
}

// encoding/json matches struct fields by Unicode simple folding.
// Use the smallest rune in each fold cycle so equivalent names share a map key.
func foldInputRune(r rune) rune {
	for {
		next := unicode.SimpleFold(r)
		if next <= r {
			return next
		}
		r = next
	}
}

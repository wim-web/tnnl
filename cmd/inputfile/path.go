package inputfile

import "errors"

// Path is a string flag that requires a nonempty file name when supplied.
type Path string

func (p *Path) Set(value string) error {
	if value == "" {
		return errors.New("file name must not be empty")
	}
	*p = Path(value)
	return nil
}

func (p Path) String() string { return string(p) }
func (Path) Type() string     { return "string" }

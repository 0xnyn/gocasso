package overlay

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// notThe explains an error of encoding/json to a person: the file is not what it
// should be. Of other errors, such as those of our own UnmarshalJSON, it only says
// what was expected.
func notThe(expected string, err error) error {
	var syntax *json.SyntaxError
	var kind *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntax), errors.Is(err, io.ErrUnexpectedEOF):
		return fmt.Errorf("it is not JSON; %s is expected", expected)
	case errors.As(err, &kind) && kind.Field != "":
		return fmt.Errorf("it is not %s: %q in it is of the wrong kind (%s)", expected, kind.Field, kind.Value)
	case errors.As(err, &kind):
		return fmt.Errorf("it is not %s, but only a JSON %s", expected, kind.Value)
	}
	return fmt.Errorf("it is not %s: %w", expected, err)
}

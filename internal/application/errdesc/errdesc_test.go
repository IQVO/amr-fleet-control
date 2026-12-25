package errdesc

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"
)

type pgLike struct{}

func (pgLike) Error() string    { return `invalid input: "secret"` }
func (pgLike) SQLState() string { return "22P02" }

func TestDescribeNeverQuotesInput(t *testing.T) {
	var n struct {
		A int `json:"a"`
	}
	typeErr := json.Unmarshal([]byte(`{"a":1e999}`), &n)
	syntaxErr := json.Unmarshal([]byte(`{secret`), &n)
	_, timeErr := time.Parse(time.RFC3339, "secret")
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{fmt.Errorf("save: %w", pgLike{}), "postgres error SQLSTATE 22P02"},
		{typeErr, "field a: cannot decode JSON number"},
		{syntaxErr, "invalid JSON"},
		{timeErr, "invalid timestamp"},
		{errors.New("broker\r\n down"), "broker down"},
	} {
		if got := Describe(c.err); got != c.want {
			t.Errorf("Describe(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}

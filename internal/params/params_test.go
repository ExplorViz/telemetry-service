package params

import (
	"net/url"
	"testing"
)

func TestParseLimit(t *testing.T) {
	limit, err := ParseLimit(url.Values{"limit": {"25"}})
	if err != nil || limit == nil || *limit != 25 {
		t.Errorf("got %v, %v, want 25", limit, err)
	}

	limit, err = ParseLimit(url.Values{})
	if err != nil || limit != nil {
		t.Errorf("limit should be optional, got %v, %v", limit, err)
	}

	for _, s := range []string{"abc", "-1", "1.5", " 5"} {
		if _, err := ParseLimit(url.Values{"limit": {s}}); err == nil {
			t.Errorf("expected error for limit %q", s)
		}
	}
}

// Package params parses query parameters that are shared by the endpoints of the service.
package params

import (
	"fmt"
	"net/url"
	"strconv"
)

// ParseLimit parses the optional "limit" query parameter, which restricts the number of retrieved rows.
// It returns nil if the parameter is absent, meaning that the number of rows is not restricted,
// and an error if its value is not a valid unsigned integer.
func ParseLimit(query url.Values) (*uint64, error) {
	s := query.Get("limit")
	if s == "" {
		return nil, nil
	}

	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return nil, fmt.Errorf(`invalid value %s for parameter "limit"`, s)
	}
	return &v, nil
}

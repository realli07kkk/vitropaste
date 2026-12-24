//go:build !darwin && !windows

package systemproxy

import (
	"context"
	"net/url"
)

func Lookup(context.Context, *url.URL) (*url.URL, error) { return nil, nil }

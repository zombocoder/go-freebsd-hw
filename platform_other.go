//go:build !freebsd

package hw

import "fmt"

func nativePlatform() (platform, error) {
	return nil, fmt.Errorf("%w: go-freebsd-hw reads FreeBSD; pass WithSysctl for tests", ErrUnsupported)
}

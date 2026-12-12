// Package native makes the system calls go-freebsd-hw needs: the
// PCIOCGETCONF, SIOCGIFCAP and SIOCGIFMEDIA ioctls and cpuset_getaffinity.
// It uses no cgo; layouts come from internal/abi and are checked against
// the headers by the ABI tests. Every function is read-only.
package native

//go:build freebsd && !amd64

package native

// CPUVendor returns "" where there is no CPUID instruction.
func CPUVendor() string { return "" }

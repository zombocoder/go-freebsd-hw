//go:build freebsd && amd64

package native

func cpuid(leaf, sub uint32) (eax, ebx, ecx, edx uint32)

// CPUVendor returns the CPUID vendor string, such as "GenuineIntel".
func CPUVendor() string {
	_, b, c, d := cpuid(0, 0)
	v := make([]byte, 0, 12)
	for _, r := range []uint32{b, d, c} {
		v = append(v, byte(r), byte(r>>8), byte(r>>16), byte(r>>24))
	}
	return string(v)
}

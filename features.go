package hw

import (
	"reflect"
	"runtime"
	"sort"
	"strings"

	"golang.org/x/sys/cpu"
)

// hostCPUFeatures lists the CPU features golang.org/x/sys/cpu detected,
// in lower case without the "Has" prefix (for example "aes", "avx2").
// x/sys/cpu checks OS support for vector state where that matters.
func hostCPUFeatures() []string {
	var v reflect.Value
	switch runtime.GOARCH {
	case "amd64", "386":
		v = reflect.ValueOf(cpu.X86)
	case "arm64":
		v = reflect.ValueOf(cpu.ARM64)
	default:
		return []string{}
	}
	out := []string{}
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if name, ok := strings.CutPrefix(f.Name, "Has"); ok && f.Type.Kind() == reflect.Bool && v.Field(i).Bool() {
			out = append(out, strings.ToLower(name))
		}
	}
	sort.Strings(out)
	return out
}

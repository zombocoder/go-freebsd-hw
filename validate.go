package hw

import (
	"fmt"
	"strings"
)

// Requirements describe what a product needs from the machine. Zero
// fields are not checked.
type Requirements struct {
	MinUsableCPUs   int      `json:"min_usable_cpus,omitempty"`
	MinMemoryBytes  uint64   `json:"min_memory_bytes,omitempty"`   // checked against hw.physmem
	MinDeviceNICs   int      `json:"min_device_nics,omitempty"`    // interfaces backed by a device driver
	NICCapabilities []string `json:"nic_capabilities,omitempty"`   // each counted NIC must support all of these
	MinNICSpeedMbps uint64   `json:"min_nic_speed_mbps,omitempty"` // negotiated speed of each counted NIC
	MinDisks        int      `json:"min_disks,omitempty"`
	MinDiskBytes    uint64   `json:"min_disk_bytes,omitempty"` // largest disk
	CPUFeatures     []string `json:"cpu_features,omitempty"`   // e.g. ["aes", "pclmulqdq"]
	Arch            []string `json:"arch,omitempty"`           // allowed hw.machine_arch values
}

// Verdict is the outcome of a check.
type Verdict string

// Verdicts. Indeterminate means a needed fact is unknown: it never passes.
const (
	Pass          Verdict = "pass"
	Fail          Verdict = "fail"
	Indeterminate Verdict = "indeterminate"
)

// Issue is one failed or undecidable check.
type Issue struct {
	Code    string  `json:"code"`
	Path    string  `json:"path"` // field path in the inventory, e.g. "network[em0].speed_mbps"
	Verdict Verdict `json:"verdict"`
	Message string  `json:"message"`
}

// Validation is the result of ValidateRequirements.
type Validation struct {
	Verdict Verdict `json:"verdict"`
	Issues  []Issue `json:"issues"`
}

// ValidateRequirements checks an inventory against requirements. Any
// failed check makes the result Fail; otherwise any unknown fact makes it
// Indeterminate; only a fully known match is Pass. A domain that was not
// collected makes the checks that need it indeterminate.
func ValidateRequirements(inv Inventory, req Requirements) Validation {
	v := Validation{Verdict: Pass, Issues: []Issue{}}
	add := func(code, path string, verdict Verdict, format string, args ...any) {
		v.Issues = append(v.Issues, Issue{Code: code, Path: path, Verdict: verdict, Message: fmt.Sprintf(format, args...)})
		switch {
		case verdict == Fail:
			v.Verdict = Fail
		case verdict == Indeterminate && v.Verdict == Pass:
			v.Verdict = Indeterminate
		}
	}
	collected := map[Domain]bool{}
	for _, d := range inv.Domains {
		collected[d.Domain] = d.Collected
	}
	need := func(d Domain, code string) bool {
		if !collected[d] {
			add(code, string(d), Indeterminate, "%s inventory was not collected", d)
			return false
		}
		return true
	}

	if len(req.Arch) > 0 && need(DomainSystem, "arch") {
		ok := false
		for _, a := range req.Arch {
			ok = ok || a == inv.System.MachineArch
		}
		if !ok {
			add("arch", "system.machine_arch", Fail, "architecture %s is not one of %s", inv.System.MachineArch, strings.Join(req.Arch, ", "))
		}
	}
	if req.MinUsableCPUs > 0 && need(DomainCPU, "cpus") {
		if cpus, ok := inv.CPU.Usable.Get(); !ok {
			add("cpus", "cpu.usable", Indeterminate, "usable CPUs unknown (%s)", inv.CPU.Usable.State)
		} else if len(cpus) < req.MinUsableCPUs {
			add("cpus", "cpu.usable", Fail, "%d usable CPUs, need %d", len(cpus), req.MinUsableCPUs)
		}
	}
	if len(req.CPUFeatures) > 0 && need(DomainCPU, "cpu-features") {
		have := map[string]bool{}
		for _, f := range inv.CPU.Features {
			have[f] = true
		}
		for _, f := range req.CPUFeatures {
			if !have[f] {
				add("cpu-features", "cpu.features", Fail, "CPU feature %q not available", f)
			}
		}
	}
	if req.MinMemoryBytes > 0 && need(DomainMemory, "memory") {
		if inv.Memory.Physical < req.MinMemoryBytes {
			add("memory", "memory.physical", Fail, "%d bytes of memory, need %d", inv.Memory.Physical, req.MinMemoryBytes)
		}
	}
	if (req.MinDeviceNICs > 0 || len(req.NICCapabilities) > 0 || req.MinNICSpeedMbps > 0) && need(DomainNetwork, "nics") {
		good, unknown := 0, 0
		for _, n := range inv.Network {
			if n.Kind != KindDevice {
				continue
			}
			path := "network[" + n.Name + "]"
			okNIC, unknownNIC := true, false
			if len(req.NICCapabilities) > 0 {
				if n.Capabilities.State != Known {
					unknownNIC = true
				} else {
					sup := map[string]bool{}
					for _, c := range n.Capabilities.Supported {
						sup[c] = true
					}
					for _, c := range req.NICCapabilities {
						if !sup[c] {
							okNIC = false
							add("nic-capability", path+".capabilities", Fail, "%s does not support %s", n.Name, c)
						}
					}
				}
			}
			if req.MinNICSpeedMbps > 0 {
				s, ok := n.SpeedMbps.Get()
				switch {
				case !ok:
					unknownNIC = true
					add("nic-speed", path+".speed_mbps", Indeterminate, "%s speed unknown (%s)", n.Name, n.SpeedMbps.State)
				case s < req.MinNICSpeedMbps:
					okNIC = false
					add("nic-speed", path+".speed_mbps", Fail, "%s runs at %d Mb/s, need %d", n.Name, s, req.MinNICSpeedMbps)
				}
			}
			switch {
			case !okNIC:
			case unknownNIC:
				unknown++
			default:
				good++
			}
		}
		if req.MinDeviceNICs > 0 && good < req.MinDeviceNICs {
			if good+unknown >= req.MinDeviceNICs {
				add("nics", "network", Indeterminate, "%d NICs qualify and %d are unknown, need %d", good, unknown, req.MinDeviceNICs)
			} else {
				add("nics", "network", Fail, "%d qualifying device NICs, need %d", good, req.MinDeviceNICs)
			}
		}
	}
	if (req.MinDisks > 0 || req.MinDiskBytes > 0) && need(DomainStorage, "disks") {
		disks := 0
		for _, d := range inv.Storage {
			if d.MediaSize > 0 { // not an empty removable drive
				disks++
			}
		}
		if disks < req.MinDisks {
			add("disks", "storage", Fail, "%d disks with media, need %d", disks, req.MinDisks)
		}
		if req.MinDiskBytes > 0 {
			var largest uint64
			for _, d := range inv.Storage {
				largest = max(largest, d.MediaSize)
			}
			if largest < req.MinDiskBytes {
				add("disk-size", "storage", Fail, "largest disk has %d bytes, need %d", largest, req.MinDiskBytes)
			}
		}
	}
	return v
}

// Redacted returns a copy safe to share for diagnostics: MAC addresses,
// disk serials and MAC-based stable IDs are replaced.
func (inv Inventory) Redacted() Inventory {
	out := inv
	out.Network = append([]NIC(nil), inv.Network...)
	for i := range out.Network {
		n := &out.Network[i]
		if n.MAC != "" {
			n.MAC = "redacted"
		}
		if strings.HasPrefix(n.StableID, "mac:") {
			n.StableID = "mac:redacted"
		}
	}
	out.Storage = append([]Disk(nil), inv.Storage...)
	for i := range out.Storage {
		if out.Storage[i].Ident.State == Known {
			out.Storage[i].Ident = missing[string](Denied, "redacted")
		}
	}
	return out
}

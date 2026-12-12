// Package hw discovers FreeBSD hardware for installers, planners and
// diagnostics: system and boot facts, CPU topology and usable CPUs,
// memory, PCI devices, NICs with link, media, offloads and queues, GEOM
// disks, interrupts and crypto capability.
//
// It only reads, needs no privileges, uses no cgo and runs no programs:
// data comes from sysctl (through go-freebsd-sysctl), the /dev/pci
// PCIOCGETCONF ioctl, the SIOCGIFCAP and SIOCGIFMEDIA ioctls,
// cpuset_getaffinity(2) and the kernel's GEOM and scheduler XML.
//
// Every fact that can be missing is an Observation: a value with the
// source it came from, or a State saying why there is none (unavailable,
// denied, unsupported, unknown). Nothing is guessed from interface names.
// Discover collects each domain independently, so one failing domain is
// reported in Inventory.Domains and Inventory.Warnings while the others
// are still returned.
//
//	c, err := hw.New()
//	if err != nil {
//		return err
//	}
//	defer c.Close()
//	inv, err := c.Discover(ctx, hw.DiscoverOptions{})
//	v := hw.ValidateRequirements(inv, hw.Requirements{MinDeviceNICs: 2, MinNICSpeedMbps: 1000})
//
// Disk serial numbers are only read when DiscoverOptions.IncludeSerials
// is set; Inventory.Redacted removes them and MAC addresses for sharing.
package hw

package hw

import "time"

// SchemaVersion is the version of the Inventory JSON schema.
const SchemaVersion = "1"

// State says how much is known about an observed value.
type State string

// Observation states.
const (
	Known       State = "known"       // Value is set
	Unavailable State = "unavailable" // the system does not expose it here
	Denied      State = "denied"      // the system refused (permissions, jail)
	Unsupported State = "unsupported" // this library cannot read it on this platform/driver
	Unknown     State = "unknown"     // exposed, but the value is not meaningful now (e.g. link down)
)

// Observation is a value together with where it came from and whether it
// is known at all. Unknown values are never guessed.
type Observation[T any] struct {
	Value  *T     `json:"value,omitempty"`
	Source string `json:"source,omitempty"`
	State  State  `json:"state"`
}

// Get returns the value and whether it is known.
func (o Observation[T]) Get() (T, bool) {
	if o.State == Known && o.Value != nil {
		return *o.Value, true
	}
	var zero T
	return zero, false
}

func known[T any](v T, source string) Observation[T] {
	return Observation[T]{Value: &v, Source: source, State: Known}
}

func missing[T any](state State, source string) Observation[T] {
	return Observation[T]{Source: source, State: state}
}

// Domain names one part of the inventory.
type Domain string

// Inventory domains.
const (
	DomainSystem     Domain = "system"
	DomainCPU        Domain = "cpu"
	DomainMemory     Domain = "memory"
	DomainPCI        Domain = "pci"
	DomainNetwork    Domain = "network"
	DomainStorage    Domain = "storage"
	DomainInterrupts Domain = "interrupts"
	DomainCrypto     Domain = "crypto"
)

// AllDomains lists every domain in collection order.
var AllDomains = []Domain{DomainSystem, DomainCPU, DomainMemory, DomainPCI, DomainNetwork, DomainStorage, DomainInterrupts, DomainCrypto}

// Inventory is a read-only snapshot of the machine. It is collected one
// domain after another, so it is not perfectly consistent under hotplug.
type Inventory struct {
	SchemaVersion string         `json:"schema_version"`
	CollectedAt   time.Time      `json:"collected_at"`
	Domains       []DomainStatus `json:"domains"`
	System        SystemInfo     `json:"system"`
	CPU           CPUInfo        `json:"cpu"`
	Memory        MemoryInfo     `json:"memory"`
	PCI           []PCIDevice    `json:"pci"`
	Network       []NIC          `json:"network"`
	Storage       []Disk         `json:"storage"`
	Interrupts    []Interrupt    `json:"interrupts"`
	Crypto        CryptoInfo     `json:"crypto"`
	Warnings      []Warning      `json:"warnings"`
}

// DomainStatus reports whether a domain was collected.
type DomainStatus struct {
	Domain    Domain `json:"domain"`
	Collected bool   `json:"collected"`
	Error     string `json:"error,omitempty"`
}

// Warning is a structured note about partial or doubtful data.
type Warning struct {
	Domain  Domain `json:"domain"`
	Code    string `json:"code"`
	Subject string `json:"subject,omitempty"`
	Message string `json:"message"`
	Source  string `json:"source,omitempty"`
}

// SystemInfo identifies the OS and the machine type.
type SystemInfo struct {
	KernelRelease  string              `json:"kernel_release"`
	KernelReldate  int64               `json:"kernel_reldate"`
	KernelIdent    string              `json:"kernel_ident"`
	Userland       Observation[string] `json:"userland"`
	Machine        string              `json:"machine"`
	MachineArch    string              `json:"machine_arch"`
	VMGuest        string              `json:"vm_guest"`       // kern.vm_guest: none, kvm, bhyve, hv, vmware, xen, ...
	Virtualization string              `json:"virtualization"` // physical, virtual or unknown
	BootMethod     Observation[string] `json:"boot_method"`
}

// CPUInfo describes processors. Logical counts what exists; Usable counts
// what this process may run on.
type CPUInfo struct {
	Model          string              `json:"model"`
	Vendor         Observation[string] `json:"vendor"`
	Logical        int                 `json:"logical"`
	Cores          Observation[int]    `json:"cores"`
	ThreadsPerCore Observation[int]    `json:"threads_per_core"`
	Usable         Observation[[]int]  `json:"usable"`
	NUMADomains    int                 `json:"numa_domains"`
	Topology       *CPUGroup           `json:"topology,omitempty"`
	Features       []string            `json:"features"`
}

// CPUGroup is one node of the scheduler topology (kern.sched.topology_spec).
type CPUGroup struct {
	Level      int         `json:"level"`
	CacheLevel int         `json:"cache_level"`
	CPUs       []int       `json:"cpus"`
	Flags      []string    `json:"flags,omitempty"` // e.g. THREAD, SMT, NODE
	Children   []*CPUGroup `json:"children,omitempty"`
}

// MemoryInfo uses bytes throughout.
type MemoryInfo struct {
	Physical  uint64              `json:"physical"` // hw.physmem: usable by the kernel
	Real      Observation[uint64] `json:"real"`     // hw.realmem: installed, as reported by firmware
	PageSize  uint64              `json:"page_size"`
	Available Observation[uint64] `json:"available"` // free + inactive pages: an estimate
	Domains   []MemoryDomain      `json:"domains,omitempty"`
}

// MemoryDomain is one NUMA domain's memory.
type MemoryDomain struct {
	Domain int                 `json:"domain"`
	Free   Observation[uint64] `json:"free"`
}

// PCIDevice is one PCI function.
type PCIDevice struct {
	Address    string           `json:"address"` // pci<domain>:<bus>:<slot>:<function>
	Domain     uint32           `json:"domain"`
	Bus        uint8            `json:"bus"`
	Slot       uint8            `json:"slot"`
	Function   uint8            `json:"function"`
	Vendor     uint16           `json:"vendor"`
	Device     uint16           `json:"device"`
	SubVendor  uint16           `json:"subvendor"`
	SubDevice  uint16           `json:"subdevice"`
	Class      uint8            `json:"class"`
	Subclass   uint8            `json:"subclass"`
	ProgIF     uint8            `json:"progif"`
	Revision   uint8            `json:"revision"`
	Driver     string           `json:"driver,omitempty"` // attached driver, "" if none
	Unit       int              `json:"unit"`
	NUMADomain Observation[int] `json:"numa_domain"`
	Source     string           `json:"source"`
}

// NICKind classifies an interface.
type NICKind string

// Interface kinds. Device means the interface belongs to a device driver
// (a PCI NIC, or a NIC the hypervisor provides); everything else is a
// software interface.
const (
	KindDevice   NICKind = "device"
	KindLoopback NICKind = "loopback"
	KindVLAN     NICKind = "vlan"
	KindBridge   NICKind = "bridge"
	KindLAGG     NICKind = "lagg"
	KindTunnel   NICKind = "tunnel"
	KindVirtual  NICKind = "virtual" // tap, epair, wg, pflog, ...
)

// NIC is one network interface.
type NIC struct {
	Name         string              `json:"name"`
	Index        int                 `json:"index"`
	Kind         NICKind             `json:"kind"`
	Driver       string              `json:"driver,omitempty"`
	Unit         int                 `json:"unit"`
	StableID     string              `json:"stable_id"` // pci:<address>, mac:<mac> or name:<name>
	PCIAddress   string              `json:"pci_address,omitempty"`
	Parent       string              `json:"parent,omitempty"` // device tree parent, e.g. pci0, virtio_pci2
	Paravirtual  Observation[bool]   `json:"paravirtual"`
	MAC          string              `json:"mac,omitempty"`
	MTU          int                 `json:"mtu"`
	Up           bool                `json:"up"`
	Running      bool                `json:"running"`
	Link         Observation[bool]   `json:"link"`
	Media        Observation[string] `json:"media"`
	SpeedMbps    Observation[uint64] `json:"speed_mbps"`
	Capabilities Capabilities        `json:"capabilities"`
	Queues       Queues              `json:"queues"`
	NUMADomain   Observation[int]    `json:"numa_domain"`
}

// Capabilities are the IFCAP bits, by ifconfig(8) name, that the driver
// supports and that are enabled now.
type Capabilities struct {
	State     State    `json:"state"`
	Supported []string `json:"supported,omitempty"`
	Enabled   []string `json:"enabled,omitempty"`
}

// Queues are the receive and transmit queues of a NIC, if a driver
// adapter knows how to read them.
type Queues struct {
	RX      Observation[int] `json:"rx"`
	TX      Observation[int] `json:"tx"`
	RXCPUs  []int            `json:"rx_cpus,omitempty"` // CPU each RX queue is bound to, -1 if none
	Adapter string           `json:"adapter,omitempty"`
}

// Disk is a GEOM DISK provider (a whole disk, never a partition).
type Disk struct {
	Name         string              `json:"name"`
	MediaSize    uint64              `json:"media_size"`
	SectorSize   uint32              `json:"sector_size"`
	StripeSize   uint64              `json:"stripe_size"` // often the physical sector size
	Description  string              `json:"description,omitempty"`
	Ident        Observation[string] `json:"ident"`         // serial; only with DiscoverOptions.IncludeSerials
	RotationRate Observation[int]    `json:"rotation_rate"` // RPM, 0 for SSD
}

// Interrupt is one interrupt source and its count since boot.
type Interrupt struct {
	Name     string             `json:"name"`
	IRQ      Observation[int]   `json:"irq"`
	Devices  string             `json:"devices,omitempty"`
	Count    uint64             `json:"count"`
	Affinity Observation[[]int] `json:"affinity"`
}

// CryptoInfo separates what the CPU can do from what the kernel uses.
// Neither implies that an application or TLS stack is accelerated.
type CryptoInfo struct {
	Instructions  []string          `json:"instructions"`   // CPU features relevant to crypto
	KernelDrivers []string          `json:"kernel_drivers"` // attached crypto drivers, e.g. aesni, armv8crypto, ossl
	KTLS          Observation[bool] `json:"ktls"`           // kern.ipc.tls.enable
}

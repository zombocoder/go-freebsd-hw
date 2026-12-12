package hw

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/zombocoder/go-freebsd-hw/internal/abi"
	"github.com/zombocoder/go-freebsd-sysctl"
)

// ErrUnsupported is returned by New on platforms other than FreeBSD.
var ErrUnsupported = errors.New("hw: unsupported platform")

// ErrClosed is returned after Close.
var ErrClosed = errors.New("hw: client closed")

// platform is the native, non-sysctl access the client needs. The
// FreeBSD implementation is in platform_freebsd.go; tests use a fake.
type platform interface {
	pciConfs(maxDevices int) ([]abi.PCIConf, error)
	interfaces() ([]net.Interface, error)
	ifCap(name string) (supported, enabled uint32, err error)
	ifMedia(name string) (abi.Media, error)
	affinity(which int, id int64) ([]int, error)
	cpuVendor() string
	cpuFeatures() []string
	readFile(path string) ([]byte, error)
}

// Option configures a Client.
type Option func(*Client) error

// WithSysctl uses an existing sysctl client, for example one built on
// sysctltest. The hw client does not close it.
func WithSysctl(c *sysctl.Client) Option {
	return func(h *Client) error {
		if c == nil {
			return fmt.Errorf("hw: nil sysctl client")
		}
		h.sys, h.ownSys = c, false
		return nil
	}
}

// WithQueueAdapters replaces the NIC queue adapters (default:
// DefaultQueueAdapters).
func WithQueueAdapters(a ...QueueAdapter) Option {
	return func(h *Client) error {
		h.adapters = a
		return nil
	}
}

func withPlatform(p platform) Option {
	return func(h *Client) error {
		h.plat = p
		return nil
	}
}

// Client collects hardware inventory. It only reads; it never changes
// the system. It is safe for concurrent use.
type Client struct {
	sys      *sysctl.Client
	ownSys   bool
	plat     platform
	adapters []QueueAdapter
	now      func() time.Time
	closed   bool
}

// New returns a client. It does not touch the system.
func New(opts ...Option) (*Client, error) {
	h := &Client{adapters: DefaultQueueAdapters(), now: time.Now}
	for _, o := range opts {
		if err := o(h); err != nil {
			return nil, err
		}
	}
	if h.plat == nil {
		p, err := nativePlatform()
		if err != nil && h.sys == nil {
			return nil, err
		}
		h.plat = p
	}
	if h.sys == nil {
		s, err := sysctl.New()
		if err != nil {
			return nil, err
		}
		h.sys, h.ownSys = s, true
	}
	return h, nil
}

// Close releases the sysctl client if New created it. Close is
// idempotent.
func (h *Client) Close() error {
	if h.closed {
		return nil
	}
	h.closed = true
	if h.ownSys {
		return h.sys.Close()
	}
	return nil
}

// DiscoverOptions select what Discover collects.
type DiscoverOptions struct {
	// Domains to collect; nil means AllDomains.
	Domains []Domain
	// IncludeSerials reports disk serial numbers. Off by default.
	IncludeSerials bool
	// MaxDevices bounds PCI functions, interfaces, disks and interrupts
	// (default 4096 each).
	MaxDevices int
}

// Discover collects the inventory. A domain that fails is recorded in
// Domains and Warnings and the rest is still collected; the returned
// error is non-nil only for a closed client or a cancelled ctx.
func (h *Client) Discover(ctx context.Context, opts DiscoverOptions) (Inventory, error) {
	inv := Inventory{SchemaVersion: SchemaVersion, CollectedAt: h.now().UTC(), PCI: []PCIDevice{}, Network: []NIC{}, Storage: []Disk{}, Interrupts: []Interrupt{}, Warnings: []Warning{}}
	if h.closed {
		return inv, ErrClosed
	}
	if opts.MaxDevices <= 0 {
		opts.MaxDevices = 4096
	}
	domains := opts.Domains
	if domains == nil {
		domains = AllDomains
	}
	c := &collector{h: h, ctx: ctx, opts: opts, inv: &inv}
	for _, d := range domains {
		if err := ctx.Err(); err != nil {
			return inv, err
		}
		var err error
		switch d {
		case DomainSystem:
			err = c.system()
		case DomainCPU:
			err = c.cpu()
		case DomainMemory:
			err = c.memory()
		case DomainPCI:
			err = c.pci()
		case DomainNetwork:
			err = c.network()
		case DomainStorage:
			err = c.storage()
		case DomainInterrupts:
			err = c.interrupts()
		case DomainCrypto:
			err = c.crypto()
		default:
			err = fmt.Errorf("unknown domain %q", d)
		}
		st := DomainStatus{Domain: d, Collected: err == nil}
		if err != nil {
			st.Error = err.Error()
			c.warn(d, "domain-failed", "", err.Error(), "")
		}
		inv.Domains = append(inv.Domains, st)
	}
	return inv, ctx.Err()
}

// CPU collects only the CPU domain.
func (h *Client) CPU(ctx context.Context) (CPUInfo, error) {
	inv, err := h.one(ctx, DomainCPU)
	return inv.CPU, err
}

// Memory collects only the memory domain.
func (h *Client) Memory(ctx context.Context) (MemoryInfo, error) {
	inv, err := h.one(ctx, DomainMemory)
	return inv.Memory, err
}

// PCI collects only the PCI domain.
func (h *Client) PCI(ctx context.Context) ([]PCIDevice, error) {
	inv, err := h.one(ctx, DomainPCI)
	return inv.PCI, err
}

// Network collects only the network domain.
func (h *Client) Network(ctx context.Context) ([]NIC, error) {
	inv, err := h.one(ctx, DomainNetwork)
	return inv.Network, err
}

// Storage collects only the storage domain (without serials).
func (h *Client) Storage(ctx context.Context) ([]Disk, error) {
	inv, err := h.one(ctx, DomainStorage)
	return inv.Storage, err
}

// Interrupts collects only the interrupts domain.
func (h *Client) Interrupts(ctx context.Context) ([]Interrupt, error) {
	inv, err := h.one(ctx, DomainInterrupts)
	return inv.Interrupts, err
}

func (h *Client) one(ctx context.Context, d Domain) (Inventory, error) {
	inv, err := h.Discover(ctx, DiscoverOptions{Domains: []Domain{d}})
	if err != nil {
		return inv, err
	}
	if len(inv.Domains) == 1 && !inv.Domains[0].Collected {
		return inv, errors.New(inv.Domains[0].Error)
	}
	return inv, nil
}

type collector struct {
	h    *Client
	ctx  context.Context
	opts DiscoverOptions
	inv  *Inventory
	vm   string
}

func (c *collector) warn(d Domain, code, subject, msg, source string) {
	c.inv.Warnings = append(c.inv.Warnings, Warning{Domain: d, Code: code, Subject: subject, Message: msg, Source: source})
}

func stateOf(err error) State {
	switch {
	case errors.Is(err, sysctl.ErrNotFound), errors.Is(err, syscall.ENOENT), errors.Is(err, syscall.ENXIO):
		return Unavailable
	case errors.Is(err, sysctl.ErrPermission), errors.Is(err, syscall.EPERM), errors.Is(err, syscall.EACCES):
		return Denied
	case errors.Is(err, ErrUnsupported), errors.Is(err, syscall.ENOTTY), errors.Is(err, syscall.EOPNOTSUPP),
		errors.Is(err, syscall.EINVAL):
		return Unsupported
	}
	return Unavailable
}

func (c *collector) str(name string) (string, error) { return c.h.sys.GetString(c.ctx, name) }
func (c *collector) i64(name string) (int64, error)  { return c.h.sys.GetInt(c.ctx, name) }

// anyInt reads a single integer of either signedness.
func (c *collector) anyInt(name string) (int64, error) {
	v, err := c.h.sys.Get(c.ctx, name)
	if err != nil {
		return 0, err
	}
	switch {
	case v.Kind.IsSigned() && v.Len() == 1:
		return v.Int, nil
	case v.Kind.IsInteger() && v.Len() == 1:
		return int64(v.Uint), nil
	}
	return 0, fmt.Errorf("%s: not a single integer (%s)", name, v.Kind)
}

func (c *collector) system() error {
	s := &c.inv.System
	var err error
	if s.KernelRelease, err = c.str("kern.osrelease"); err != nil {
		return err
	}
	s.KernelReldate, _ = c.anyInt("kern.osreldate")
	s.KernelIdent, _ = c.str("kern.ident")
	s.Machine, _ = c.str("hw.machine")
	s.MachineArch, _ = c.str("hw.machine_arch")

	s.Userland = missing[string](Unavailable, "/bin/freebsd-version")
	if b, err := c.h.plat.readFile("/bin/freebsd-version"); err == nil {
		if v, ok := parseUserland(b); ok {
			s.Userland = known(v, "/bin/freebsd-version")
		}
	} else {
		s.Userland = missing[string](stateOf(err), "/bin/freebsd-version")
	}

	vm, err := c.str("kern.vm_guest")
	switch {
	case err != nil:
		s.Virtualization = "unknown"
		c.warn(DomainSystem, "vm-guest-unknown", "", err.Error(), "kern.vm_guest")
	case vm == "none":
		s.VMGuest, s.Virtualization = vm, "physical"
	default:
		s.VMGuest, s.Virtualization = vm, "virtual"
	}
	c.vm = s.Virtualization

	if bm, err := c.str("machdep.bootmethod"); err == nil {
		s.BootMethod = known(bm, "machdep.bootmethod")
	} else {
		s.BootMethod = missing[string](stateOf(err), "machdep.bootmethod")
	}
	return nil
}

func parseUserland(b []byte) (string, bool) {
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "USERLAND_VERSION="); ok {
			v = strings.Trim(v, `"'`)
			if v != "" && !strings.ContainsAny(v, "$`\\ ") {
				return v, true
			}
		}
	}
	return "", false
}

func (c *collector) cpu() error {
	p := &c.inv.CPU
	model, err := c.str("hw.model")
	if err != nil {
		return err
	}
	p.Model = model
	n, err := c.anyInt("hw.ncpu")
	if err != nil {
		return err
	}
	p.Logical = int(n)
	if v := c.h.plat.cpuVendor(); v != "" {
		p.Vendor = known(v, "cpuid")
	} else {
		p.Vendor = missing[string](Unsupported, "cpuid")
	}
	if v, err := c.anyInt("kern.smp.cores"); err == nil {
		p.Cores = known(int(v), "kern.smp.cores")
	} else {
		p.Cores = missing[int](stateOf(err), "kern.smp.cores")
	}
	if v, err := c.anyInt("kern.smp.threads_per_core"); err == nil {
		p.ThreadsPerCore = known(int(v), "kern.smp.threads_per_core")
	} else {
		p.ThreadsPerCore = missing[int](stateOf(err), "kern.smp.threads_per_core")
	}
	if cpus, err := c.h.plat.affinity(abi.CPUWhichPID, -1); err == nil {
		p.Usable = known(cpus, "cpuset_getaffinity(2)")
		if len(cpus) < p.Logical {
			c.warn(DomainCPU, "restricted-cpuset", "", fmt.Sprintf("process may use %d of %d CPUs", len(cpus), p.Logical), "cpuset_getaffinity(2)")
		}
	} else {
		p.Usable = missing[[]int](stateOf(err), "cpuset_getaffinity(2)")
	}
	p.NUMADomains = 1
	if v, err := c.anyInt("vm.ndomains"); err == nil && v > 0 {
		p.NUMADomains = int(v)
	}
	if spec, err := c.str("kern.sched.topology_spec"); err == nil {
		if t, err := parseTopology([]byte(spec)); err == nil {
			p.Topology = t
		} else {
			c.warn(DomainCPU, "topology-unparsable", "", err.Error(), "kern.sched.topology_spec")
		}
	} else {
		c.warn(DomainCPU, "topology-unavailable", "", err.Error(), "kern.sched.topology_spec")
	}
	p.Features = c.h.plat.cpuFeatures()
	if p.Features == nil {
		p.Features = []string{}
	}
	return nil
}

func (c *collector) memory() error {
	m := &c.inv.Memory
	phys, err := c.anyInt("hw.physmem")
	if err != nil {
		return err
	}
	m.Physical = uint64(phys)
	ps, err := c.anyInt("hw.pagesize")
	if err != nil {
		return err
	}
	m.PageSize = uint64(ps)
	if v, err := c.anyInt("hw.realmem"); err == nil {
		m.Real = known(uint64(v), "hw.realmem")
	} else {
		m.Real = missing[uint64](stateOf(err), "hw.realmem")
	}
	const src = "(vm.stats.vm.v_free_count + v_inactive_count) * hw.pagesize"
	free, err1 := c.anyInt("vm.stats.vm.v_free_count")
	inact, err2 := c.anyInt("vm.stats.vm.v_inactive_count")
	if err1 == nil && err2 == nil {
		m.Available = known(uint64(free+inact)*m.PageSize, src)
	} else {
		m.Available = missing[uint64](stateOf(errors.Join(err1, err2)), src)
	}
	nd, err := c.anyInt("vm.ndomains")
	if err != nil || nd < 1 {
		nd = 1
	}
	for d := 0; d < int(nd) && d < 64; d++ {
		name := fmt.Sprintf("vm.domain.%d.stats.free_count", d)
		md := MemoryDomain{Domain: d}
		if v, err := c.anyInt(name); err == nil {
			md.Free = known(uint64(v)*m.PageSize, name)
		} else {
			md.Free = missing[uint64](stateOf(err), name)
		}
		m.Domains = append(m.Domains, md)
	}
	return nil
}

func pciAddress(domain uint32, bus, slot, fn uint8) string {
	return fmt.Sprintf("pci%d:%d:%d:%d", domain, bus, slot, fn)
}

func (c *collector) pci() error {
	confs, err := c.h.plat.pciConfs(c.opts.MaxDevices)
	if err != nil && len(confs) == 0 {
		c.warn(DomainPCI, "devpci-unavailable", "", err.Error()+"; falling back to the device tree, which lists only attached devices", "/dev/pci")
		devs, ferr := c.pciFromDeviceTree()
		if ferr != nil {
			return errors.Join(err, ferr)
		}
		c.inv.PCI = devs
		return nil
	}
	if err != nil {
		c.warn(DomainPCI, "devpci-partial", "", err.Error(), "/dev/pci")
	}
	single := c.singleDomain()
	for _, p := range confs {
		d := PCIDevice{
			Address: pciAddress(p.Domain, p.Bus, p.Slot, p.Function),
			Domain:  p.Domain, Bus: p.Bus, Slot: p.Slot, Function: p.Function,
			Vendor: p.Vendor, Device: p.Device, SubVendor: p.SubVendor, SubDevice: p.SubDevice,
			Class: p.Class, Subclass: p.Subclass, ProgIF: p.ProgIF, Revision: p.Revision,
			Driver: p.Driver, Unit: int(p.Unit), Source: "/dev/pci",
		}
		switch {
		case p.NUMADomain >= 0:
			d.NUMADomain = known(int(p.NUMADomain), "pci_conf.pd_numa_domain")
		case single:
			d.NUMADomain = known(0, "single NUMA domain")
		default:
			d.NUMADomain = missing[int](Unavailable, "pci_conf.pd_numa_domain")
		}
		if d.Driver == "" {
			d.Unit = -1
		}
		c.inv.PCI = append(c.inv.PCI, d)
	}
	sortPCI(c.inv.PCI)
	return nil
}

func sortPCI(ds []PCIDevice) {
	sort.Slice(ds, func(i, j int) bool {
		a, b := ds[i], ds[j]
		if a.Domain != b.Domain {
			return a.Domain < b.Domain
		}
		if a.Bus != b.Bus {
			return a.Bus < b.Bus
		}
		if a.Slot != b.Slot {
			return a.Slot < b.Slot
		}
		return a.Function < b.Function
	})
}

func (c *collector) singleDomain() bool {
	n, err := c.anyInt("vm.ndomains")
	return err == nil && n == 1
}

// pciFromDeviceTree finds attached PCI devices through
// dev.<driver>.<unit>.%location, which needs no privileges.
func (c *collector) pciFromDeviceTree() ([]PCIDevice, error) {
	nodes, err := c.h.sys.List(c.ctx, "dev")
	if err != nil && len(nodes) == 0 {
		return nil, err
	}
	var out []PCIDevice
	for _, n := range nodes {
		base, ok := strings.CutSuffix(n.Name, ".%location")
		if !ok {
			continue
		}
		loc, err := c.str(n.Name)
		if err != nil {
			continue
		}
		dom, bus, slot, fn, ok := abi.ParseDBSF(abi.ParseKV(loc)["dbsf"])
		if !ok {
			continue
		}
		parts := strings.Split(base, ".") // dev.<driver>.<unit>
		if len(parts) != 3 {
			continue
		}
		unit, _ := strconv.Atoi(parts[2])
		d := PCIDevice{Address: pciAddress(dom, bus, slot, fn), Domain: dom, Bus: bus, Slot: slot, Function: fn,
			Driver: parts[1], Unit: unit, Source: "dev.*.%location", NUMADomain: missing[int](Unavailable, "")}
		if pnp, err := c.str(base + ".%pnpinfo"); err == nil {
			kv := abi.ParseKV(pnp)
			d.Vendor, _ = abi.ParseHex16(kv["vendor"])
			d.Device, _ = abi.ParseHex16(kv["device"])
			d.SubVendor, _ = abi.ParseHex16(kv["subvendor"])
			d.SubDevice, _ = abi.ParseHex16(kv["subdevice"])
			if cl, err := strconv.ParseUint(strings.TrimPrefix(kv["class"], "0x"), 16, 32); err == nil {
				d.Class, d.Subclass, d.ProgIF = uint8(cl>>16), uint8(cl>>8), uint8(cl)
			}
		}
		out = append(out, d)
		if len(out) >= c.opts.MaxDevices {
			break
		}
	}
	sortPCI(out)
	return out, nil
}

func (c *collector) storage() error {
	doc, err := c.str("kern.geom.confxml")
	if err != nil {
		return err
	}
	disks, err := parseDisks([]byte(doc), c.opts.IncludeSerials)
	if err != nil {
		return err
	}
	sort.Slice(disks, func(i, j int) bool { return disks[i].Name < disks[j].Name })
	if len(disks) > c.opts.MaxDevices {
		disks = disks[:c.opts.MaxDevices]
	}
	c.inv.Storage = append(c.inv.Storage, disks...)
	return nil
}

func (c *collector) interrupts() error {
	names, err := c.h.sys.GetRaw(c.ctx, "hw.intrnames")
	if err != nil {
		return err
	}
	counts, err := c.h.sys.Get(c.ctx, "hw.intrcnt")
	if err != nil {
		return err
	}
	var cnt []uint64
	switch {
	case counts.Kind.IsInteger() && !counts.Kind.IsSigned():
		cnt, err = counts.Uints()
	case counts.Kind == sysctl.KindOpaque:
		cnt, err = decodeULongs(counts.Raw)
	default:
		err = fmt.Errorf("hw.intrcnt has kind %s", counts.Kind)
	}
	if err != nil {
		return err
	}
	list := abi.ParseIntrNames(names)
	for i, name := range list {
		if i >= len(cnt) || len(c.inv.Interrupts) >= c.opts.MaxDevices {
			break
		}
		if name == "" || strings.HasPrefix(name, "stray ") || name == "???" {
			continue
		}
		it := Interrupt{Name: name, Count: cnt[i], IRQ: missing[int](Unavailable, ""), Affinity: missing[[]int](Unavailable, "")}
		if rest, ok := strings.CutPrefix(name, "irq"); ok {
			num, devs, _ := strings.Cut(rest, ":")
			if n, err := strconv.Atoi(num); err == nil {
				it.Devices = strings.TrimSpace(devs)
				if it.Devices == "" && it.Count == 0 {
					continue // an unassigned IRQ slot
				}
				it.IRQ = known(n, "hw.intrnames")
				if cpus, err := c.h.plat.affinity(abi.CPUWhichIRQ, int64(n)); err == nil {
					it.Affinity = known(cpus, "cpuset_getaffinity(2)")
				} else {
					it.Affinity = missing[[]int](stateOf(err), "cpuset_getaffinity(2)")
				}
			}
		} else if _, src, ok := strings.Cut(name, ":"); ok {
			it.Devices = strings.TrimSpace(src)
		}
		c.inv.Interrupts = append(c.inv.Interrupts, it)
	}
	return nil
}

func decodeULongs(b []byte) ([]uint64, error) {
	v := sysctl.Value{Kind: sysctl.KindULong, Raw: b}
	return v.Uints()
}

// cryptoDrivers are kernel crypto(9) drivers worth reporting.
var cryptoDrivers = []string{"aesni", "armv8crypto", "ossl", "qat", "ccp", "safexcel", "padlock", "cryptocteon"}

var cryptoFeatures = map[string]bool{
	"aes": true, "pclmulqdq": true, "sha": true, "sha1": true, "sha2": true, "sha3": true, "sha512": true,
	"pmull": true, "avx2": true, "avx512f": true, "vaes": true, "vpclmulqdq": true, "avx512vaes": true,
	"avx512vpclmulqdq": true, "rdrand": true, "rdseed": true, "gfni": true, "avx512gfni": true,
}

func (c *collector) crypto() error {
	ci := &c.inv.Crypto
	ci.Instructions = []string{}
	ci.KernelDrivers = []string{}
	for _, f := range c.h.plat.cpuFeatures() {
		if cryptoFeatures[f] {
			ci.Instructions = append(ci.Instructions, f)
		}
	}
	for _, d := range cryptoDrivers {
		if ok, _ := c.h.sys.Exists(c.ctx, "dev."+d+".0.%driver"); ok {
			ci.KernelDrivers = append(ci.KernelDrivers, d)
		}
	}
	if v, err := c.anyInt("kern.ipc.tls.enable"); err == nil {
		ci.KTLS = known(v != 0, "kern.ipc.tls.enable")
	} else {
		ci.KTLS = missing[bool](stateOf(err), "kern.ipc.tls.enable")
	}
	return nil
}

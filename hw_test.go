package hw

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/zombocoder/go-freebsd-hw/internal/abi"
	"github.com/zombocoder/go-freebsd-sysctl"
	"github.com/zombocoder/go-freebsd-sysctl/sysctltest"
)

var ctx = context.Background()

const rd = sysctl.FlagRead

type fakePlatform struct {
	pci      []abi.PCIConf
	pciErr   error
	ifs      []net.Interface
	caps     map[string][2]uint32
	media    map[string]abi.Media
	cpus     []int
	features []string
}

func (f *fakePlatform) pciConfs(int) ([]abi.PCIConf, error)  { return f.pci, f.pciErr }
func (f *fakePlatform) interfaces() ([]net.Interface, error) { return f.ifs, nil }
func (f *fakePlatform) ifCap(name string) (uint32, uint32, error) {
	c, ok := f.caps[name]
	if !ok {
		return 0, 0, syscall.EINVAL
	}
	return c[0], c[1], nil
}
func (f *fakePlatform) ifMedia(name string) (abi.Media, error) {
	m, ok := f.media[name]
	if !ok {
		return abi.Media{}, syscall.EINVAL
	}
	return m, nil
}
func (f *fakePlatform) affinity(which int, id int64) ([]int, error) {
	if which == abi.CPUWhichIRQ && id == 3 {
		return nil, syscall.ENOENT
	}
	return f.cpus, nil
}
func (f *fakePlatform) cpuVendor() string     { return "GenuineIntel" }
func (f *fakePlatform) cpuFeatures() []string { return f.features }
func (f *fakePlatform) readFile(p string) ([]byte, error) {
	if p == "/bin/freebsd-version" {
		return []byte("#!/bin/sh\nUSERLAND_VERSION=\"15.1-RELEASE-p8\"\n"), nil
	}
	return nil, os.ErrNotExist
}

func ifmib(name string, typ, link uint8, mtu uint32, baud uint64) []byte {
	b := make([]byte, abi.IfMIBDataSize)
	copy(b, name)
	d := b[abi.IfMIBDataOffData:]
	d[0], d[4] = typ, link
	binary.NativeEndian.PutUint32(d[8:], mtu)
	binary.NativeEndian.PutUint64(d[16:], baud)
	return b
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// world builds a fake i7-6700 box with em0 (PCI, iflib), lo0 and a bridge.
func world(t *testing.T) (*Client, *sysctltest.Tree, *fakePlatform) {
	t.Helper()
	tr := sysctltest.New()
	tr.AddString("kern.osrelease", "15.1-RELEASE-p8", rd)
	tr.AddInt("kern.osreldate", sysctl.KindInt, 1501000, rd)
	tr.AddString("kern.ident", "GENERIC", rd)
	tr.AddString("hw.machine", "amd64", rd)
	tr.AddString("hw.machine_arch", "amd64", rd)
	tr.AddString("kern.vm_guest", "none", rd)
	tr.AddString("machdep.bootmethod", "UEFI", rd)
	tr.AddString("hw.model", "Intel(R) Core(TM) i7-6700 CPU @ 3.40GHz", rd)
	tr.AddInt("hw.ncpu", sysctl.KindInt, 8, rd)
	tr.AddInt("kern.smp.cores", sysctl.KindInt, 4, rd)
	tr.AddInt("kern.smp.threads_per_core", sysctl.KindInt, 2, rd)
	tr.AddInt("vm.ndomains", sysctl.KindInt, 1, rd)
	tr.AddString("kern.sched.topology_spec", readFixture(t, "topology-i7-6700.xml"), rd)
	tr.AddUint("hw.physmem", sysctl.KindULong, 64<<30, rd)
	tr.AddUint("hw.realmem", sysctl.KindULong, 64<<30, rd)
	tr.AddInt("hw.pagesize", sysctl.KindInt, 4096, rd)
	tr.AddUint("vm.stats.vm.v_free_count", sysctl.KindUint, 1000, rd)
	tr.AddUint("vm.stats.vm.v_inactive_count", sysctl.KindUint, 24, rd)
	tr.AddUint("vm.domain.0.stats.free_count", sysctl.KindUint, 1000, rd)
	tr.AddString("kern.geom.confxml", readFixture(t, "geom-confxml-15.1.xml"), rd)
	names := []byte("???                \x00irq1: atkbd0       \x00irq3:              \x00stray irq1         \x00cpu0:timer         \x00")
	tr.AddRaw("hw.intrnames", sysctl.KindOpaque, rd, names)
	var cnt []byte
	for _, v := range []uint64{0, 5, 0, 0, 99} {
		cnt = binary.NativeEndian.AppendUint64(cnt, v)
	}
	tr.AddRaw("hw.intrcnt", sysctl.KindOpaque, rd, cnt)
	tr.AddInt("kern.ipc.tls.enable", sysctl.KindInt, 1, rd)
	tr.AddString("dev.aesni.0.%driver", "aesni", rd)

	// net.link.generic.ifdata.<index>.<1 general | 3 drivername>
	ifd := "net.link.generic.ifdata"
	tr.AddRaw(ifd, sysctl.KindNode, rd, nil)
	for i, it := range []struct {
		name, drv string
		typ, link uint8
	}{{"em0", "em0", abi.IFTEther, abi.LinkStateUp}, {"lo0", "lo0", abi.IFTLoop, abi.LinkStateUp}, {"br0", "bridge0", abi.IFTBridge, abi.LinkStateUp}} {
		idx := ifd + ".i" + string(rune('1'+i))
		tr.AddRaw(idx+".general", sysctl.KindOpaque, rd, ifmib(it.name, it.typ, it.link, 1500, 1_000_000_000))
		tr.AddRaw(idx+".unused", sysctl.KindOpaque, rd, nil)
		tr.AddRaw(idx+".drivername", sysctl.KindString, rd, append([]byte(it.drv), 0))
	}
	tr.AddString("dev.em.0.%parent", "pci0", rd)
	tr.AddString("dev.em.0.%location", "slot=31 function=6 dbsf=pci0:0:31:6 handle=\\_SB_.PCI0.GLAN", rd)
	tr.AddString("dev.em.0.%pnpinfo", "vendor=0x8086 device=0x15b7 subvendor=0x1734 subdevice=0x121f class=0x020000", rd)
	tr.AddInt("dev.em.0.iflib.override_nrxqs", sysctl.KindInt, 0, rd)
	tr.AddInt("dev.em.0.iflib.rxq0.cpu", sysctl.KindInt, 7, rd)
	tr.AddInt("dev.em.0.iflib.rxq1.cpu", sysctl.KindInt, 3, rd)
	tr.AddInt("dev.em.0.iflib.txq0.txq_cidx", sysctl.KindInt, 0, rd)
	tr.AddInt("dev.em.0.iflib.txq1.txq_cidx", sysctl.KindInt, 0, rd)

	mac, _ := net.ParseMAC("90:1b:0e:b8:95:15")
	fp := &fakePlatform{
		pci: []abi.PCIConf{
			{Domain: 0, Bus: 0, Slot: 31, Function: 6, Vendor: 0x8086, Device: 0x15b7, Class: 2, Driver: "em", Unit: 0, NUMADomain: -1},
			{Domain: 0, Bus: 0, Slot: 0, Function: 0, Vendor: 0x8086, Device: 0x191f, Class: 6, Driver: "hostb", NUMADomain: -1},
			{Domain: 0, Bus: 0, Slot: 22, Function: 0, Vendor: 0x8086, Class: 7, Driver: "", NUMADomain: -1},
		},
		ifs: []net.Interface{
			{Index: 1, Name: "em0", MTU: 1500, HardwareAddr: mac, Flags: net.FlagUp | net.FlagRunning},
			{Index: 2, Name: "lo0", MTU: 16384, Flags: net.FlagUp | net.FlagRunning | net.FlagLoopback},
			{Index: 3, Name: "br0", MTU: 1500, HardwareAddr: mac, Flags: net.FlagUp},
		},
		caps: map[string][2]uint32{"em0": {1<<0 | 1<<1 | 1<<8 | 1<<10, 1<<0 | 1<<1}, "lo0": {1 << 19, 1 << 19}},
		media: map[string]abi.Media{
			"em0": {Current: abi.IFMEther | abi.IFMAuto, Status: abi.IFMAValid | abi.IFMActive, Active: abi.IFMEther | 16},
		},
		cpus:     []int{0, 1, 2, 3, 4, 5, 6, 7},
		features: []string{"aes", "avx2", "pclmulqdq", "sse42"},
	}
	s, err := sysctl.New(sysctl.WithBackend(tr))
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(WithSysctl(s), withPlatform(fp))
	if err != nil {
		t.Fatal(err)
	}
	h.now = func() time.Time { return time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC) }
	return h, tr, fp
}

func TestDiscover(t *testing.T) {
	h, _, _ := world(t)
	inv, err := h.Discover(ctx, DiscoverOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range inv.Domains {
		if !d.Collected {
			t.Errorf("%s: %s", d.Domain, d.Error)
		}
	}
	if len(inv.Warnings) != 0 {
		t.Errorf("warnings: %+v", inv.Warnings)
	}
	s := inv.System
	if s.Virtualization != "physical" || s.KernelRelease != "15.1-RELEASE-p8" {
		t.Errorf("system %+v", s)
	}
	if v, _ := s.Userland.Get(); v != "15.1-RELEASE-p8" {
		t.Errorf("userland %+v", s.Userland)
	}
	if v, _ := s.BootMethod.Get(); v != "UEFI" {
		t.Errorf("boot %+v", s.BootMethod)
	}

	c := inv.CPU
	if c.Logical != 8 || c.Topology == nil || len(c.Topology.Children) != 4 || !c.Topology.Children[0].HasFlag("SMT") {
		t.Errorf("cpu %+v topology %+v", c, c.Topology)
	}
	if v, _ := c.Cores.Get(); v != 4 {
		t.Errorf("cores %+v", c.Cores)
	}
	if u, _ := c.Usable.Get(); len(u) != 8 {
		t.Errorf("usable %+v", c.Usable)
	}

	if a, _ := inv.Memory.Available.Get(); a != 1024*4096 {
		t.Errorf("available %+v", inv.Memory.Available)
	}

	if len(inv.PCI) != 3 || inv.PCI[0].Address != "pci0:0:0:0" || inv.PCI[2].Address != "pci0:0:31:6" {
		t.Fatalf("pci %+v", inv.PCI)
	}
	if inv.PCI[1].Unit != -1 || inv.PCI[1].Driver != "" {
		t.Errorf("unattached device %+v", inv.PCI[1])
	}
	if d, _ := inv.PCI[0].NUMADomain.Get(); d != 0 || inv.PCI[0].NUMADomain.Source != "single NUMA domain" {
		t.Errorf("numa %+v", inv.PCI[0].NUMADomain)
	}

	if len(inv.Network) != 3 {
		t.Fatalf("network %+v", inv.Network)
	}
	br, em, lo := inv.Network[0], inv.Network[1], inv.Network[2]
	if em.Kind != KindDevice || em.Driver != "em" || em.PCIAddress != "pci0:0:31:6" || em.StableID != "pci:pci0:0:31:6" {
		t.Errorf("em0 %+v", em)
	}
	if sp, _ := em.SpeedMbps.Get(); sp != 1000 || em.SpeedMbps.Source != "SIOCGIFMEDIA active" {
		t.Errorf("em0 speed %+v", em.SpeedMbps)
	}
	if m, _ := em.Media.Get(); m != "1000baseT" {
		t.Errorf("em0 media %+v", em.Media)
	}
	if strings.Join(em.Capabilities.Supported, ",") != "rxcsum,txcsum,tso4,lro" || strings.Join(em.Capabilities.Enabled, ",") != "rxcsum,txcsum" {
		t.Errorf("em0 caps %+v", em.Capabilities)
	}
	if rx, _ := em.Queues.RX.Get(); rx != 2 || em.Queues.Adapter != "iflib" || len(em.Queues.RXCPUs) != 2 || em.Queues.RXCPUs[0] != 7 {
		t.Errorf("em0 queues %+v", em.Queues)
	}
	if pv, ok := em.Paravirtual.Get(); !ok || pv {
		t.Errorf("em0 paravirtual %+v", em.Paravirtual)
	}
	if lo.Kind != KindLoopback || lo.StableID != "name:lo0" {
		t.Errorf("lo0 %+v", lo)
	}
	if br.Kind != KindBridge || br.Media.State != Unsupported || br.Capabilities.State != Unsupported {
		t.Errorf("br0 %+v", br)
	}
	if sp, ok := br.SpeedMbps.Get(); !ok || sp != 1000 || !strings.Contains(br.SpeedMbps.Source, "nominal") {
		t.Errorf("bridge speed must be marked nominal: %+v", br.SpeedMbps)
	}

	if len(inv.Storage) != 2 || inv.Storage[0].Name != "ada0" || inv.Storage[0].MediaSize != 480103981056 || inv.Storage[0].Ident.State != Denied {
		t.Errorf("storage %+v", inv.Storage)
	}

	if len(inv.Interrupts) != 2 || inv.Interrupts[0].Name != "irq1: atkbd0" || inv.Interrupts[0].Count != 5 || inv.Interrupts[1].Count != 99 {
		t.Errorf("interrupts %+v", inv.Interrupts)
	}
	if irq, _ := inv.Interrupts[0].IRQ.Get(); irq != 1 || inv.Interrupts[0].Devices != "atkbd0" {
		t.Errorf("irq %+v", inv.Interrupts[0])
	}

	cr := inv.Crypto
	if strings.Join(cr.Instructions, ",") != "aes,avx2,pclmulqdq" || strings.Join(cr.KernelDrivers, ",") != "aesni" {
		t.Errorf("crypto %+v", cr)
	}
}

func TestDomainFailureIsIsolated(t *testing.T) {
	h, tr, _ := world(t)
	tr.Remove("hw.model")
	tr.SetHook(func(op sysctltest.Op, name string) error {
		if name == "kern.geom.confxml" && op == sysctltest.OpRead {
			return syscall.EPERM
		}
		return nil
	})
	inv, err := h.Discover(ctx, DiscoverOptions{})
	if err != nil {
		t.Fatal(err)
	}
	failed := map[Domain]bool{}
	for _, d := range inv.Domains {
		if !d.Collected {
			failed[d.Domain] = true
		}
	}
	if len(failed) != 2 || !failed[DomainCPU] || !failed[DomainStorage] {
		t.Errorf("failed domains %v", failed)
	}
	if len(inv.Network) != 3 || len(inv.Warnings) != 2 {
		t.Errorf("rest not collected: %d nics, warnings %+v", len(inv.Network), inv.Warnings)
	}
	if _, err := h.CPU(ctx); err == nil {
		t.Error("CPU() hid the failure")
	}
}

func TestVirtioNICFindsPCIAncestor(t *testing.T) {
	h, tr, fp := world(t)
	mac, _ := net.ParseMAC("58:9c:fc:00:00:01")
	fp.ifs = append(fp.ifs, net.Interface{Index: 4, Name: "vtnet0", MTU: 1500, HardwareAddr: mac, Flags: net.FlagUp | net.FlagRunning})
	fp.media["vtnet0"] = abi.Media{Current: abi.IFMEther | abi.IFMAuto, Status: abi.IFMAValid | abi.IFMActive, Active: abi.IFMEther | 26}
	ifd := "net.link.generic.ifdata.i4"
	tr.AddRaw(ifd+".general", sysctl.KindOpaque, rd, ifmib("vtnet0", abi.IFTEther, abi.LinkStateUp, 1500, 10_000_000_000))
	tr.AddRaw(ifd+".unused", sysctl.KindOpaque, rd, nil)
	tr.AddRaw(ifd+".drivername", sysctl.KindString, rd, []byte("vtnet0\x00"))
	tr.AddString("dev.vtnet.0.%parent", "virtio_pci0", rd)
	tr.AddString("dev.vtnet.0.%location", "", rd)
	tr.AddInt("dev.vtnet.0.act_vq_pairs", sysctl.KindInt, 4, rd)
	tr.AddString("dev.virtio_pci.0.%parent", "pci0", rd)
	tr.AddString("dev.virtio_pci.0.%location", "slot=3 function=0 dbsf=pci0:0:3:0", rd)

	nics, err := h.Network(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var vt NIC
	for _, n := range nics {
		if n.Name == "vtnet0" {
			vt = n
		}
	}
	if vt.PCIAddress != "pci0:0:3:0" || vt.StableID != "pci:pci0:0:3:0" || vt.Parent != "virtio_pci0" {
		t.Errorf("vtnet0 %+v", vt)
	}
	if pv, _ := vt.Paravirtual.Get(); !pv || !strings.Contains(vt.SpeedMbps.Source, "nominal") {
		t.Errorf("paravirtual %+v speed %+v", vt.Paravirtual, vt.SpeedMbps)
	}
	if rx, _ := vt.Queues.RX.Get(); rx != 4 || vt.Queues.Adapter != "vtnet" {
		t.Errorf("queues %+v", vt.Queues)
	}
}

func TestPCIFallsBackToDeviceTree(t *testing.T) {
	h, _, fp := world(t)
	fp.pci, fp.pciErr = nil, syscall.EACCES
	inv, _ := h.Discover(ctx, DiscoverOptions{Domains: []Domain{DomainPCI}})
	if len(inv.PCI) != 1 {
		t.Fatalf("pci %+v", inv.PCI)
	}
	d := inv.PCI[0]
	if d.Address != "pci0:0:31:6" || d.Driver != "em" || d.Vendor != 0x8086 || d.Device != 0x15b7 || d.Class != 2 || d.Source != "dev.*.%location" {
		t.Errorf("%+v", d)
	}
	if len(inv.Warnings) != 1 || inv.Warnings[0].Code != "devpci-unavailable" {
		t.Errorf("warnings %+v", inv.Warnings)
	}
}

func TestSerialsOnlyOnRequest(t *testing.T) {
	h, _, _ := world(t)
	inv, _ := h.Discover(ctx, DiscoverOptions{Domains: []Domain{DomainStorage}, IncludeSerials: true})
	if v, ok := inv.Storage[0].Ident.Get(); !ok || v != "REDACTED-SERIAL" {
		t.Errorf("ident %+v", inv.Storage[0].Ident)
	}
	r := inv.Redacted()
	if r.Storage[0].Ident.State == Known || inv.Storage[0].Ident.State != Known {
		t.Error("Redacted did not copy-and-redact")
	}
}

func TestRedactedNetwork(t *testing.T) {
	h, _, _ := world(t)
	inv, _ := h.Discover(ctx, DiscoverOptions{Domains: []Domain{DomainNetwork}})
	r := inv.Redacted()
	for _, n := range r.Network {
		if n.MAC != "" && n.MAC != "redacted" {
			t.Errorf("%s MAC %s", n.Name, n.MAC)
		}
	}
	if inv.Network[1].MAC == "redacted" {
		t.Error("original modified")
	}
}

func TestDeterministicJSON(t *testing.T) {
	h, _, _ := world(t)
	a, _ := h.Discover(ctx, DiscoverOptions{})
	b, _ := h.Discover(ctx, DiscoverOptions{})
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Error("inventory JSON is not deterministic")
	}
}

func TestCancelAndClose(t *testing.T) {
	h, _, _ := world(t)
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := h.Discover(cctx, DiscoverOptions{}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancel: %v", err)
	}
	h.Close()
	h.Close()
	if _, err := h.Discover(ctx, DiscoverOptions{}); !errors.Is(err, ErrClosed) {
		t.Errorf("closed: %v", err)
	}
}

func TestValidateRequirements(t *testing.T) {
	h, _, _ := world(t)
	inv, _ := h.Discover(ctx, DiscoverOptions{})
	ok := Requirements{MinUsableCPUs: 4, MinMemoryBytes: 8 << 30, MinDeviceNICs: 1, NICCapabilities: []string{"rxcsum"},
		MinNICSpeedMbps: 1000, MinDisks: 1, MinDiskBytes: 32 << 30, CPUFeatures: []string{"aes"}, Arch: []string{"amd64"}}
	if v := ValidateRequirements(inv, ok); v.Verdict != Pass {
		t.Errorf("pass: %+v", v)
	}
	if v := ValidateRequirements(inv, Requirements{MinDeviceNICs: 2}); v.Verdict != Fail {
		t.Errorf("two NICs: %+v", v)
	}
	if v := ValidateRequirements(inv, Requirements{MinNICSpeedMbps: 10000}); v.Verdict != Fail || v.Issues[0].Path != "network[em0].speed_mbps" {
		t.Errorf("10G: %+v", v)
	}
	// Unknown speed must not pass.
	inv.Network[1].SpeedMbps = missing[uint64](Unknown, "link down")
	if v := ValidateRequirements(inv, Requirements{MinDeviceNICs: 1, MinNICSpeedMbps: 1000}); v.Verdict != Indeterminate {
		t.Errorf("unknown speed: %+v", v)
	}
	partial, _ := h.Discover(ctx, DiscoverOptions{Domains: []Domain{DomainCPU}})
	if v := ValidateRequirements(partial, Requirements{MinDisks: 1}); v.Verdict != Indeterminate {
		t.Errorf("uncollected domain: %+v", v)
	}
}

func TestParseTopologyRejectsBadInput(t *testing.T) {
	for _, doc := range []string{
		"", "<groups></groups>", "<groups><group level=\"1\"><cpu count=\"3\">0, 1</cpu></group></groups>",
		"<groups><group level=\"1\"><cpu count=\"1\">x</cpu></group></groups>",
		"<groups>" + strings.Repeat("<group><cpu count=\"0\"></cpu><children>", 20) + strings.Repeat("</children></group>", 20) + "</groups>",
	} {
		if _, err := parseTopology([]byte(doc)); err == nil {
			t.Errorf("accepted %q", doc)
		}
	}
}

func FuzzParseTopology(f *testing.F) {
	f.Add([]byte(`<groups><group level="1" cache-level="0"><cpu count="2" mask="3">0, 1</cpu></group></groups>`))
	f.Fuzz(func(t *testing.T, b []byte) {
		g, err := parseTopology(b)
		if err == nil && g == nil {
			t.Fatal("nil group without error")
		}
	})
}

func FuzzParseDisks(f *testing.F) {
	f.Add([]byte(`<mesh><class><name>DISK</name><geom><provider><name>ada0</name><mediasize>1</mediasize></provider></geom></class></mesh>`), false)
	f.Fuzz(func(t *testing.T, b []byte, serials bool) {
		ds, err := parseDisks(b, serials)
		if err != nil {
			return
		}
		for _, d := range ds {
			if !serials && d.Ident.State == Known {
				t.Fatal("serial leaked")
			}
		}
	})
}

func TestParseUserland(t *testing.T) {
	if v, ok := parseUserland([]byte(`USERLAND_VERSION="15.1-RELEASE-p8"`)); !ok || v != "15.1-RELEASE-p8" {
		t.Error(v)
	}
	for _, bad := range []string{"", `USERLAND_VERSION="$(rm -rf /)"`, `USERLAND_VERSION=""`} {
		if _, ok := parseUserland([]byte(bad)); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestSplitDriver(t *testing.T) {
	for in, want := range map[string]string{"em0": "em/0", "mlx5_core12": "mlx5_core/12", "vtnet3": "vtnet/3"} {
		d, u, ok := splitDriver(in)
		if !ok || d+"/"+itoa(u) != want {
			t.Errorf("%s: %s %d", in, d, u)
		}
	}
	if _, _, ok := splitDriver("lo"); ok {
		t.Error("no unit accepted")
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

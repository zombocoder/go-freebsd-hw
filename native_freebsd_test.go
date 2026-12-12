//go:build freebsd

package hw_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/zombocoder/go-freebsd-hw"
)

// Native tests read the running machine and compare with base utilities,
// which serve only as test oracles. They need no privileges.

var ctx = context.Background()

func oracle(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		t.Fatalf("%s %v: %v", name, args, err)
	}
	return string(out)
}

func discover(t *testing.T) hw.Inventory {
	t.Helper()
	c, err := hw.New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	inv, err := c.Discover(ctx, hw.DiscoverOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range inv.Domains {
		if !d.Collected {
			t.Errorf("domain %s: %s", d.Domain, d.Error)
		}
	}
	for _, w := range inv.Warnings {
		t.Logf("warning: %+v", w)
	}
	return inv
}

func TestNativeSystemCPUMemory(t *testing.T) {
	inv := discover(t)
	if got, want := inv.System.KernelRelease, strings.TrimSpace(oracle(t, "/sbin/sysctl", "-n", "kern.osrelease")); got != want {
		t.Errorf("kernel %q, want %q", got, want)
	}
	if u, ok := inv.System.Userland.Get(); !ok || u != strings.TrimSpace(oracle(t, "/bin/freebsd-version", "-u")) {
		t.Errorf("userland %+v", inv.System.Userland)
	}
	if got := fmt.Sprint(inv.CPU.Logical); got != strings.TrimSpace(oracle(t, "/sbin/sysctl", "-n", "hw.ncpu")) {
		t.Errorf("ncpu %s", got)
	}
	// cpuset -g: "pid -1 mask: 0, 1, 2, 3"
	m := regexp.MustCompile(`mask: (.*)`).FindStringSubmatch(oracle(t, "/usr/bin/cpuset", "-g"))
	usable, _ := inv.CPU.Usable.Get()
	if m == nil || strings.Trim(strings.ReplaceAll(fmt.Sprint(usable), " ", ", "), "[]") != strings.TrimSpace(m[1]) {
		t.Errorf("usable %v, cpuset says %v", usable, m)
	}
	if inv.CPU.Topology == nil || len(inv.CPU.Topology.CPUs) != inv.CPU.Logical {
		t.Errorf("topology %+v", inv.CPU.Topology)
	}
	if fmt.Sprint(inv.Memory.Physical) != strings.TrimSpace(oracle(t, "/sbin/sysctl", "-n", "hw.physmem")) {
		t.Errorf("physmem %d", inv.Memory.Physical)
	}
	if a, ok := inv.Memory.Available.Get(); !ok || a == 0 || a > inv.Memory.Physical {
		t.Errorf("available %+v", inv.Memory.Available)
	}
}

// pciconf -l: "em0@pci0:0:31:6:	class=0x020000 rev=0x31 hdr=0x00 vendor=0x8086 device=0x15b7 ..."
var pciLine = regexp.MustCompile(`^([a-z0-9_]+?)(\d+)@(pci\d+:\d+:\d+:\d+):\s+class=0x([0-9a-f]{6}) rev=0x([0-9a-f]+) hdr=0x[0-9a-f]+ vendor=0x([0-9a-f]{4}) device=0x([0-9a-f]{4})`)

func TestNativePCIMatchesPciconf(t *testing.T) {
	inv := discover(t)
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(oracle(t, "/usr/sbin/pciconf", "-l")), "\n") {
		m := pciLine.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("unparsed pciconf line %q", line)
		}
		drv := m[1] + m[2]
		if m[1] == "none" {
			drv = "-"
		}
		want[m[3]] = fmt.Sprintf("%s class=%s vendor=%s device=%s", drv, m[4], m[6], m[7])
	}
	got := map[string]string{}
	for _, d := range inv.PCI {
		drv := "-"
		if d.Driver != "" {
			drv = fmt.Sprintf("%s%d", d.Driver, d.Unit)
		}
		got[d.Address] = fmt.Sprintf("%s class=%02x%02x%02x vendor=%04x device=%04x", drv, d.Class, d.Subclass, d.ProgIF, d.Vendor, d.Device)
	}
	if len(got) != len(want) {
		t.Errorf("%d PCI functions, pciconf lists %d", len(got), len(want))
	}
	for addr, w := range want {
		if got[addr] != w {
			t.Errorf("%s: got %q, pciconf %q", addr, got[addr], w)
		}
	}
}

var capLine = regexp.MustCompile(`(?m)^\t(capabilities|options)=[0-9a-f]+<([^>]*)>`)

func TestNativeNetworkMatchesIfconfig(t *testing.T) {
	inv := discover(t)
	names := strings.Fields(oracle(t, "/sbin/ifconfig", "-l"))
	sort.Strings(names)
	var got []string
	for _, n := range inv.Network {
		got = append(got, n.Name)
	}
	if strings.Join(got, " ") != strings.Join(names, " ") {
		t.Errorf("interfaces %v, ifconfig -l %v", got, names)
	}
	known := map[string]bool{}
	for _, n := range []string{"rxcsum", "txcsum", "vlan_mtu", "vlan_hwtagging", "jumbo_mtu", "vlan_hwcsum", "tso4", "tso6", "lro",
		"wol_ucast", "wol_mcast", "wol_magic", "vlan_hwfilter", "vlan_hwtso", "linkstate", "netmap", "rxcsum_ipv6", "txcsum_ipv6", "hwstats", "mextpg"} {
		known[n] = true
	}
	for _, n := range inv.Network {
		out := oracle(t, "/sbin/ifconfig", "-m", n.Name)
		for _, m := range capLine.FindAllStringSubmatch(out, -1) {
			var want []string
			for _, c := range strings.Split(strings.ToLower(m[2]), ",") {
				if known[c] {
					want = append(want, c)
				}
			}
			list := n.Capabilities.Enabled
			if m[1] == "capabilities" {
				list = n.Capabilities.Supported
			}
			var have []string
			for _, c := range list {
				if known[c] {
					have = append(have, c)
				}
			}
			sort.Strings(want)
			sort.Strings(have)
			if strings.Join(have, ",") != strings.Join(want, ",") {
				t.Errorf("%s %s: %v, ifconfig %v", n.Name, m[1], have, want)
			}
		}
		if n.Kind == hw.KindDevice {
			if media, ok := n.Media.Get(); ok && media != "none" && !strings.Contains(out, "("+media) {
				t.Errorf("%s media %q not in ifconfig output", n.Name, media)
			}
			if n.Parent != "" && strings.HasPrefix(n.Parent, "virtio_pci") && n.PCIAddress == "" {
				t.Errorf("%s on %s has no PCI address", n.Name, n.Parent)
			}
			if n.Driver == "" || n.StableID == "" {
				t.Errorf("%s: %+v", n.Name, n)
			}
			t.Logf("%s: driver %s pci %s speed %+v queues rx=%+v tx=%+v adapter=%s", n.Name, n.Driver, n.PCIAddress, n.SpeedMbps, n.Queues.RX, n.Queues.TX, n.Queues.Adapter)
		}
	}
}

func TestNativeDisksMatchKernDisks(t *testing.T) {
	inv := discover(t)
	want := strings.Fields(oracle(t, "/sbin/sysctl", "-n", "kern.disks"))
	sort.Strings(want)
	var got []string
	for _, d := range inv.Storage {
		got = append(got, d.Name)
		// A drive without media (an empty cd0) is a disk of size 0.
		if d.SectorSize == 0 || d.Ident.State == hw.Known {
			t.Errorf("%+v", d)
		}
	}
	// kern.disks also lists md(4) and cd(4) devices, which are DISK geoms too.
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("disks %v, kern.disks %v", got, want)
	}
}

func TestNativeInterruptsMatchVmstat(t *testing.T) {
	inv := discover(t)
	have := map[string]bool{}
	for _, it := range inv.Interrupts {
		have[it.Name] = true
	}
	for _, line := range strings.Split(oracle(t, "/usr/bin/vmstat", "-i"), "\n")[1:] {
		f := strings.Fields(line)
		if len(f) < 3 || f[0] == "Total" {
			continue
		}
		name := strings.Join(f[:len(f)-2], " ")
		if !have[name] {
			t.Errorf("vmstat -i lists %q", name)
		}
	}
}

func openFDs(t *testing.T) int {
	out := oracle(t, "/usr/bin/procstat", "-f", fmt.Sprint(os.Getpid()))
	return strings.Count(out, "\n")
}

func TestNativeSpeedAndNoLeaks(t *testing.T) {
	c, err := hw.New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Discover(ctx, hw.DiscoverOptions{})
	before := openFDs(t)
	start := time.Now()
	const rounds = 30
	for i := 0; i < rounds; i++ {
		if _, err := c.Discover(ctx, hw.DiscoverOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	per := time.Since(start) / rounds
	if per > 5*time.Second {
		t.Errorf("Discover takes %v", per)
	}
	// The runtime and earlier oracle runs open and close descriptors of
	// their own, so the count moves by a few; a leak grows with rounds.
	if after := openFDs(t); after-before >= rounds/2 {
		t.Errorf("descriptors %d -> %d", before, after)
	}
	t.Logf("Discover: %v per call", per)
}

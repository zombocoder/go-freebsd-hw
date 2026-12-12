//go:build freebsd

package native

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/zombocoder/go-freebsd-hw/internal/abi"
)

// TestHeaderLayout is the ABI gate: a C program compiled against the
// installed headers prints every constant, size and offset this module
// hard-codes, and each must match.
func TestHeaderLayout(t *testing.T) {
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("cc not installed")
	}
	size, offs := PCIConfIOLayout()
	want := map[string]int64{
		"PCIOCGETCONF": abi.PCIOCGETCONF, "SIOCGIFCAP": abi.SIOCGIFCAP, "SIOCGIFMEDIA": abi.SIOCGIFMEDIA,
		"sizeof(struct pci_conf)": abi.PCIConfSize, "sizeof(struct pci_conf_io)": abi.PCIConfIOSize,
		"sizeof(struct ifreq)": abi.IfreqSize, "sizeof(struct ifmediareq)": abi.IfMediaReqLen,
		"sizeof(struct ifmibdata)": abi.IfMIBDataSize, "sizeof(struct if_data)": abi.IfDataSize,
		"sizeof(cpuset_t)": abi.CPUSetBytes, "IFNAMSIZ": abi.IfNameSize, "PCI_MAXNAMELEN": abi.PCIMaxNameLen,
		"offsetof(struct pci_conf, pc_sel.pc_domain)": 0, "offsetof(struct pci_conf, pc_sel.pc_bus)": 4,
		"offsetof(struct pci_conf, pc_sel.pc_dev)": 5, "offsetof(struct pci_conf, pc_sel.pc_func)": 6,
		"offsetof(struct pci_conf, pc_hdr)": 8, "offsetof(struct pci_conf, pc_subvendor)": 10,
		"offsetof(struct pci_conf, pc_subdevice)": 12, "offsetof(struct pci_conf, pc_vendor)": 14,
		"offsetof(struct pci_conf, pc_device)": 16, "offsetof(struct pci_conf, pc_class)": 18,
		"offsetof(struct pci_conf, pc_subclass)": 19, "offsetof(struct pci_conf, pc_progif)": 20,
		"offsetof(struct pci_conf, pc_revid)": 21, "offsetof(struct pci_conf, pd_name)": 22,
		"offsetof(struct pci_conf, pd_unit)": 40, "offsetof(struct pci_conf, pd_numa_domain)": 48,
		"offsetof(struct ifreq, ifr_ifru)": 16, "offsetof(struct ifreq, ifr_ifru.ifru_cap[1])": 20,
		"offsetof(struct ifmediareq, ifm_current)": 16, "offsetof(struct ifmediareq, ifm_status)": 24,
		"offsetof(struct ifmediareq, ifm_active)": 28, "offsetof(struct ifmediareq, ifm_count)": 32,
		"offsetof(struct ifmibdata, ifmd_name)": 0, "offsetof(struct ifmibdata, ifmd_data)": abi.IfMIBDataOffData,
		"offsetof(struct if_data, ifi_type)": 0, "offsetof(struct if_data, ifi_physical)": 1,
		"offsetof(struct if_data, ifi_addrlen)": 2, "offsetof(struct if_data, ifi_link_state)": 4,
		"offsetof(struct if_data, ifi_mtu)": 8, "offsetof(struct if_data, ifi_baudrate)": 16,
		"PCI_GETCONF_LAST_DEVICE": abi.PCIGetConfLastDevice, "PCI_GETCONF_LIST_CHANGED": abi.PCIGetConfListChanged,
		"PCI_GETCONF_MORE_DEVS": abi.PCIGetConfMoreDevs, "PCI_GETCONF_ERROR": abi.PCIGetConfError,
		"CPU_LEVEL_WHICH": abi.CPULevelWhich, "CPU_WHICH_PID": abi.CPUWhichPID, "CPU_WHICH_IRQ": abi.CPUWhichIRQ,
		"CPU_SETSIZE": abi.CPUSetSize, "SYS_cpuset_getaffinity": abi.SysCPUSetGetAffinity,
		"IFMIB_IFDATA": abi.IfMIBIfData, "IFDATA_GENERAL": abi.IfDataGeneral, "IFDATA_DRIVERNAME": abi.IfDataDriverName,
		"LINK_STATE_UNKNOWN": abi.LinkStateUnknown, "LINK_STATE_DOWN": abi.LinkStateDown, "LINK_STATE_UP": abi.LinkStateUp,
		"IFT_ETHER": abi.IFTEther, "IFT_LOOP": abi.IFTLoop, "IFT_L2VLAN": abi.IFTL2VLAN, "IFT_BRIDGE": abi.IFTBridge,
		"IFT_IEEE8023ADLAG": abi.IFTLAGG, "IFT_TUNNEL": abi.IFTTunnel, "IFT_GIF": abi.IFTGIF, "IFT_STF": abi.IFTSTF,
		"IFM_AVALID": abi.IFMAValid, "IFM_ACTIVE": abi.IFMActive, "IFM_NMASK": abi.IFMNMask, "IFM_TMASK": abi.IFMTMask,
		"IFM_ETHER": abi.IFMEther, "IFM_ETH_XTYPE": abi.IFMEthXType, "IFM_ETH_XSHIFT": abi.IFMEthXShift,
		"IFM_AUTO": abi.IFMAuto, "IFM_NONE": abi.IFMNone,
		"IFM_1000_T": 16, "IFM_10G_T": 26, "IFM_25G_SR": 55 | 0, "IFM_100G_DR": 97,
	}
	// Extended subtypes are stored split; compare the decoded subtype.
	ext := map[string]int64{"IFM_25G_SR": 55, "IFM_100G_DR": 97}
	// FreeBSD 14 headers carry the older struct pci_conf and request.
	hdr, err := os.ReadFile("/usr/include/sys/pciio.h")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(hdr, []byte("pd_numa_domain")) {
		t.Log("FreeBSD 14 pci_conf layout")
		want["PCIOCGETCONF"] = abi.PCIOCGETCONF14
		want["sizeof(struct pci_conf)"] = abi.PCIConf14Size
		delete(want, "offsetof(struct pci_conf, pd_numa_domain)")
	}
	for name, w := range offs {
		want[fmt.Sprintf("offsetof(struct pci_conf_io, %s)", name)] = int64(w)
	}
	want["sizeof(struct pci_conf_io)"] = int64(size)
	for bit, name := range abi.CapNames {
		want["IFCAP_B_"+strings.ToUpper(name)] = int64(bit)
	}

	var src bytes.Buffer
	src.WriteString(`#include <sys/types.h>
#include <sys/param.h>
#include <sys/ioctl.h>
#include <sys/socket.h>
#include <sys/sockio.h>
#include <sys/pciio.h>
#include <sys/cpuset.h>
#include <sys/syscall.h>
#include <net/if.h>
#include <net/if_media.h>
#include <net/if_mib.h>
#include <net/if_types.h>
#include <stddef.h>
#include <stdio.h>
int main(void) {
`)
	for name := range want {
		expr := name
		if _, ok := ext[name]; ok {
			expr = "IFM_ETHER_SUBTYPE_GET(" + name + ") & 0x1f | ((IFM_ETHER_SUBTYPE_GET(" + name + ") & IFM_ETH_XTYPE) >> IFM_ETH_XSHIFT)"
		}
		fmt.Fprintf(&src, "\tprintf(\"%%s\\t%%lld\\n\", %q, (long long)(%s));\n", name, expr)
	}
	src.WriteString("\treturn 0;\n}\n")
	dir := t.TempDir()
	c, bin := filepath.Join(dir, "p.c"), filepath.Join(dir, "p")
	if err := os.WriteFile(c, src.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(cc, "-std=c17", "-Wall", "-Werror", "-Wno-parentheses", "-o", bin, c).CombinedOutput(); err != nil {
		t.Fatalf("compile: %v\n%s", err, out)
	}
	out, err := exec.Command(bin).Output()
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		name, val, _ := strings.Cut(sc.Text(), "\t")
		got, _ := strconv.ParseInt(val, 10, 64)
		seen++
		w := want[name]
		if e, ok := ext[name]; ok {
			w = e
		}
		if got != w {
			t.Errorf("%s: header %d (%#x), Go %d (%#x)", name, got, got, w, w)
		}
	}
	if seen != len(want) {
		t.Errorf("probe printed %d of %d values", seen, len(want))
	}
}

// TestPCIConfsBothLayouts reads /dev/pci with each request the kernel
// accepts and checks they agree.
func TestPCIConfsBothLayouts(t *testing.T) {
	fd, err := syscall.Open("/dev/pci", syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		t.Skip(err)
	}
	defer syscall.Close(fd)
	cur, err := PCIConfs(4096, 3)
	if err != nil {
		t.Fatal(err)
	}
	old, err := pciConfs(fd, abi.PCIOCGETCONF14, abi.PCIConf14Size, 4096, 3)
	if err == syscall.EPERM {
		t.Skip("kernel without COMPAT_FREEBSD14")
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(old) != len(cur) || len(cur) == 0 {
		t.Fatalf("%d vs %d devices", len(old), len(cur))
	}
	for i := range cur {
		c := cur[i]
		c.NUMADomain = old[i].NUMADomain
		if c != old[i] {
			t.Errorf("%+v vs %+v", cur[i], old[i])
		}
	}
}

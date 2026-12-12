// Package abi holds the FreeBSD structures and constants go-freebsd-hw
// reads, with checked decoders. Layouts are for LP64 FreeBSD (amd64,
// arm64) and are compared with the installed headers by
// TestHeaderLayout on FreeBSD. Nothing here touches the system.
package abi

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrMalformed reports data that does not have the expected shape.
var ErrMalformed = errors.New("malformed native data")

// ioctl requests and sizes (LP64).
const (
	PCIOCGETCONF = 0xc030700a // _IOWR('p', 10, struct pci_conf_io), FreeBSD 15+

	// PCIOCGETCONF14 is the FreeBSD 14 request, whose struct pci_conf has
	// no pd_numa_domain and is PCIConf14Size bytes. FreeBSD 15 kernels
	// accept it under COMPAT_FREEBSD14.
	PCIOCGETCONF14 = 0xc0307005 // _IOWR('p', 5, struct pci_conf_io)
	PCIConf14Size  = 48
	SIOCGIFCAP     = 0xc020691f // _IOWR('i', 31, struct ifreq)
	SIOCGIFMEDIA   = 0xc0306938 // _IOWR('i', 56, struct ifmediareq)

	PCIConfSize   = 128
	PCIConfIOSize = 48
	IfreqSize     = 32
	IfMediaReqLen = 48
	IfNameSize    = 16
	PCIMaxNameLen = 16
)

// pci_conf_io status values.
const (
	PCIGetConfLastDevice  = 0
	PCIGetConfListChanged = 1
	PCIGetConfMoreDevs    = 2
	PCIGetConfError       = 3
)

// cpuset(2).
const (
	CPULevelWhich        = 3
	CPUWhichPID          = 2
	CPUWhichIRQ          = 4
	CPUSetSize           = 1024 // bits in cpuset_t
	CPUSetBytes          = CPUSetSize / 8
	SysCPUSetGetAffinity = 487
)

// ifmib(4).
const (
	IfMIBIfData      = 2
	IfDataGeneral    = 1
	IfDataDriverName = 3
	IfMIBDataSize    = 208
	IfMIBDataOffData = 56
	IfDataSize       = 152
	LinkStateUnknown = 0
	LinkStateDown    = 1
	LinkStateUp      = 2
)

// Interface types (if_types.h).
const (
	IFTOther       = 1
	IFTEther       = 6
	IFTLoop        = 24
	IFTPropVirtual = 53
	IFTIEEE80211   = 71
	IFTTunnel      = 131
	IFTL2VLAN      = 135
	IFTLAGG        = 161 // IFT_IEEE8023ADLAG
	IFTInfiniband  = 199
	IFTBridge      = 209
	IFTSTF         = 215
	IFTGIF         = 240
	IFTPFLog       = 246
	IFTPFSync      = 247
)

// Media word fields (if_media.h).
const (
	IFMAValid    = 0x1
	IFMActive    = 0x2
	IFMNMask     = 0xe0
	IFMTMask     = 0x1f
	IFMEther     = 0x20
	IFMIEEE80211 = 0x80
	IFMEthXType  = 0x7800
	IFMEthXShift = 6
	IFMAuto      = 0
	IFMNone      = 2
)

// PCIConf is a decoded struct pci_conf.
type PCIConf struct {
	Domain               uint32
	Bus, Slot, Function  uint8
	Header               uint8
	SubVendor, SubDevice uint16
	Vendor, Device       uint16
	Class, Subclass      uint8
	ProgIF, Revision     uint8
	Driver               string
	Unit                 uint64
	NUMADomain           int32
}

// DecodePCIConf decodes one struct pci_conf: PCIConfSize bytes, or
// PCIConf14Size for the FreeBSD 14 layout, which has no NUMA domain
// (reported as -1).
func DecodePCIConf(b []byte) (PCIConf, error) {
	if len(b) != PCIConfSize && len(b) != PCIConf14Size {
		return PCIConf{}, fmt.Errorf("%w: pci_conf of %d bytes", ErrMalformed, len(b))
	}
	le := binary.NativeEndian
	name := b[22 : 22+PCIMaxNameLen+1]
	if i := bytes.IndexByte(name, 0); i >= 0 {
		name = name[:i]
	} else {
		return PCIConf{}, fmt.Errorf("%w: pd_name not terminated", ErrMalformed)
	}
	numa := int32(-1)
	if len(b) == PCIConfSize {
		numa = int32(le.Uint32(b[48:]))
	}
	return PCIConf{
		Domain:     le.Uint32(b[0:]),
		Bus:        b[4],
		Slot:       b[5],
		Function:   b[6],
		Header:     b[8],
		SubVendor:  le.Uint16(b[10:]),
		SubDevice:  le.Uint16(b[12:]),
		Vendor:     le.Uint16(b[14:]),
		Device:     le.Uint16(b[16:]),
		Class:      b[18],
		Subclass:   b[19],
		ProgIF:     b[20],
		Revision:   b[21],
		Driver:     string(name),
		Unit:       le.Uint64(b[40:]),
		NUMADomain: numa,
	}, nil
}

// IfData is the part of struct if_data go-freebsd-hw uses.
type IfData struct {
	Type      uint8
	Physical  uint8
	AddrLen   uint8
	LinkState uint8
	MTU       uint32
	Baudrate  uint64
}

// DecodeIfMIBData decodes the if_data inside a struct ifmibdata returned
// by net.link.generic.ifdata.<index>.general.
func DecodeIfMIBData(b []byte) (string, IfData, error) {
	if len(b) < IfMIBDataOffData+24 {
		return "", IfData{}, fmt.Errorf("%w: ifmibdata of %d bytes", ErrMalformed, len(b))
	}
	name := b[:IfNameSize]
	if i := bytes.IndexByte(name, 0); i >= 0 {
		name = name[:i]
	}
	d := b[IfMIBDataOffData:]
	le := binary.NativeEndian
	return string(name), IfData{
		Type:      d[0],
		Physical:  d[1],
		AddrLen:   d[2],
		LinkState: d[4],
		MTU:       le.Uint32(d[8:]),
		Baudrate:  le.Uint64(d[16:]),
	}, nil
}

// Media is the result of SIOCGIFMEDIA.
type Media struct {
	Current int32
	Status  int32
	Active  int32
}

// EtherSubtype extracts the Ethernet subtype, including the extended
// subtypes stored in IFM_ETH_XTYPE.
func EtherSubtype(word int32) int {
	w := int(word)
	return (w & IFMTMask) | ((w & IFMEthXType) >> IFMEthXShift)
}

// EtherMedia names an Ethernet subtype and gives its nominal rate.
type EtherMedia struct {
	Name string
	Mbps uint64
}

// EtherSubtypes maps Ethernet subtypes (if_media.h) to name and rate.
var EtherSubtypes = map[int]EtherMedia{
	3: {"10baseT/UTP", 10}, 4: {"10base2/BNC", 10}, 5: {"10base5/AUI", 10},
	6: {"100baseTX", 100}, 7: {"100baseFX", 100}, 8: {"100baseT4", 100},
	9: {"100baseVG", 100}, 10: {"100baseT2", 100}, 11: {"1000baseSX", 1000},
	12: {"10baseSTP", 10}, 13: {"10baseFL", 10}, 14: {"1000baseLX", 1000},
	15: {"1000baseCX", 1000}, 16: {"1000baseT", 1000}, 18: {"10Gbase-LR", 10000},
	19: {"10Gbase-SR", 10000}, 20: {"10Gbase-CX4", 10000}, 21: {"2500baseSX", 2500},
	22: {"10Gbase-Twinax", 10000}, 23: {"10Gbase-Twinax-Long", 10000},
	24: {"10Gbase-LRM", 10000}, 26: {"10Gbase-T", 10000}, 27: {"40Gbase-CR4", 40000},
	28: {"40Gbase-SR4", 40000}, 29: {"40Gbase-LR4", 40000}, 30: {"1000base-KX", 1000},
	32: {"10Gbase-KX4", 10000}, 33: {"10Gbase-KR", 10000}, 34: {"10Gbase-CR1", 10000},
	35: {"20Gbase-KR2", 20000}, 36: {"2500base-KX", 2500}, 37: {"2500base-T", 2500},
	38: {"5000base-T", 5000}, 39: {"50G-PCIE", 50000}, 40: {"25G-PCIE", 25000},
	41: {"1000base-SGMII", 1000}, 42: {"10Gbase-SFI", 10000}, 43: {"40Gbase-XLPPI", 40000},
	45: {"40Gbase-KR4", 40000}, 46: {"10Gbase-ER", 10000}, 47: {"100Gbase-CR4", 100000},
	48: {"100Gbase-SR4", 100000}, 49: {"100Gbase-KR4", 100000}, 50: {"100Gbase-LR4", 100000},
	51: {"56Gbase-R4", 56000}, 52: {"100baseT", 100}, 53: {"25Gbase-CR", 25000},
	54: {"25Gbase-KR", 25000}, 55: {"25Gbase-SR", 25000}, 56: {"50Gbase-CR2", 50000},
	57: {"50Gbase-KR2", 50000}, 58: {"25Gbase-LR", 25000}, 59: {"10G-AOC", 10000},
	60: {"25G-ACC", 25000}, 61: {"25G-AOC", 25000}, 62: {"100-SGMII", 100},
	63: {"2500Base-X", 2500}, 64: {"5000Base-KR", 5000}, 65: {"25GBase-T", 25000},
	66: {"25GBase-CR-S", 25000}, 67: {"25GBase-CR1", 25000}, 68: {"25GBase-KR-S", 25000},
	69: {"5000Base-KR-S", 5000}, 70: {"5000Base-KR1", 5000}, 71: {"25G-AUI", 25000},
	72: {"40G-XLAUI", 40000}, 74: {"40GBase-ER4", 40000}, 75: {"50GBase-SR2", 50000},
	76: {"50GBase-LR2", 50000}, 78: {"50G-LAUI2", 50000}, 79: {"50G-AUI2-AC", 50000},
	80: {"50G-AUI2", 50000}, 81: {"50GBase-CP", 50000}, 82: {"50GBase-SR", 50000},
	83: {"50GBase-LR", 50000}, 84: {"50GBase-FR", 50000}, 85: {"50GBase-KR-PAM4", 50000},
	86: {"25GBase-KR1", 25000}, 87: {"50G-AUI1-AC", 50000}, 88: {"50G-AUI1", 50000},
	92: {"100G-AUI4", 100000}, 95: {"100GBase-CP2", 100000}, 96: {"100GBase-SR2", 100000},
	97: {"100GBase-DR", 100000},
}

// CapNames are the IFCAP_* bit names, by bit number, as ifconfig(8)
// prints them (lower case).
var CapNames = []string{
	0: "rxcsum", 1: "txcsum", 2: "netcons", 3: "vlan_mtu", 4: "vlan_hwtagging",
	5: "jumbo_mtu", 6: "polling", 7: "vlan_hwcsum", 8: "tso4", 9: "tso6",
	10: "lro", 11: "wol_ucast", 12: "wol_mcast", 13: "wol_magic", 14: "toe4",
	15: "toe6", 16: "vlan_hwfilter", 17: "nv", 18: "vlan_hwtso", 19: "linkstate",
	20: "netmap", 21: "rxcsum_ipv6", 22: "txcsum_ipv6", 23: "hwstats",
	24: "txrtlmt", 25: "hwrxtstmp", 26: "mextpg", 27: "txtls4", 28: "txtls6",
	29: "vxlan_hwcsum", 30: "vxlan_hwtso", 31: "txtls_rtlmt",
}

// ParseIntrNames splits hw.intrnames: fixed-width, space-padded,
// NUL-terminated entries.
func ParseIntrNames(b []byte) []string {
	var out []string
	for _, f := range bytes.Split(b, []byte{0}) {
		out = append(out, strings.TrimSpace(string(f)))
	}
	// The buffer ends with a NUL, which leaves one empty trailing field.
	if n := len(out); n > 0 && out[n-1] == "" {
		out = out[:n-1]
	}
	return out
}

// ParseKV parses the "key=value key=value" strings of %location and
// %pnpinfo. Values never contain spaces in these strings.
func ParseKV(s string) map[string]string {
	m := map[string]string{}
	for _, f := range strings.Fields(s) {
		if k, v, ok := strings.Cut(f, "="); ok {
			m[k] = v
		}
	}
	return m
}

// ParseHex16 parses "0x8086" style IDs.
func ParseHex16(s string) (uint16, bool) {
	v, err := strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 16)
	return uint16(v), err == nil
}

// ParseDBSF parses a dbsf= value: "pci<domain>:<bus>:<slot>:<function>".
func ParseDBSF(s string) (domain uint32, bus, slot, fn uint8, ok bool) {
	s, found := strings.CutPrefix(s, "pci")
	if !found {
		return 0, 0, 0, 0, false
	}
	p := strings.Split(s, ":")
	if len(p) != 4 {
		return 0, 0, 0, 0, false
	}
	var v [4]uint64
	for i, x := range p {
		n, err := strconv.ParseUint(x, 10, 32)
		if err != nil || (i > 0 && n > 255) {
			return 0, 0, 0, 0, false
		}
		v[i] = n
	}
	return uint32(v[0]), uint8(v[1]), uint8(v[2]), uint8(v[3]), true
}

// DecodeCPUSet returns the CPU numbers set in a cpuset_t.
func DecodeCPUSet(b []byte) []int {
	var cpus []int
	for i, x := range b {
		for bit := 0; bit < 8; bit++ {
			if x&(1<<bit) != 0 {
				cpus = append(cpus, i*8+bit)
			}
		}
	}
	return cpus
}

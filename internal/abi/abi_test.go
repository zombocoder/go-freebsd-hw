package abi

import (
	"encoding/binary"
	"errors"
	"testing"
)

func TestDecodePCIConf(t *testing.T) {
	b := make([]byte, PCIConfSize)
	le := binary.NativeEndian
	le.PutUint32(b[0:], 1)
	b[4], b[5], b[6], b[8] = 2, 31, 6, 0
	le.PutUint16(b[10:], 0x1734)
	le.PutUint16(b[12:], 0x121f)
	le.PutUint16(b[14:], 0x8086)
	le.PutUint16(b[16:], 0x15b7)
	b[18], b[19], b[20], b[21] = 2, 0, 0, 0x31
	copy(b[22:], "em")
	le.PutUint64(b[40:], 3)
	le.PutUint32(b[48:], 2)
	c, err := DecodePCIConf(b)
	if err != nil {
		t.Fatal(err)
	}
	want := PCIConf{Domain: 1, Bus: 2, Slot: 31, Function: 6, SubVendor: 0x1734, SubDevice: 0x121f, Vendor: 0x8086, Device: 0x15b7,
		Class: 2, Revision: 0x31, Driver: "em", Unit: 3, NUMADomain: 2}
	if c != want {
		t.Errorf("%+v", c)
	}
	c14, err := DecodePCIConf(b[:PCIConf14Size])
	want.NUMADomain = -1
	if err != nil || c14 != want {
		t.Errorf("FreeBSD 14 layout: %+v %v", c14, err)
	}
	if _, err := DecodePCIConf(b[:100]); !errors.Is(err, ErrMalformed) {
		t.Error(err)
	}
	for i := 22; i < 40; i++ {
		b[i] = 'x'
	}
	if _, err := DecodePCIConf(b); !errors.Is(err, ErrMalformed) {
		t.Error("unterminated name accepted")
	}
}

func TestEtherSubtype(t *testing.T) {
	if s := EtherSubtype(IFMEther | 16); s != 16 || EtherSubtypes[s].Mbps != 1000 {
		t.Errorf("1000baseT: %d", s)
	}
	// 25GBase-SR is extended subtype 55: low 5 bits in TMASK, the rest in XTYPE.
	word := int32(IFMEther | (55 & IFMTMask) | ((55 &^ IFMTMask) << IFMEthXShift))
	if s := EtherSubtype(word); s != 55 || EtherSubtypes[s].Mbps != 25000 {
		t.Errorf("25G: %d", s)
	}
}

func TestParsers(t *testing.T) {
	n := ParseIntrNames([]byte("irq1: atkbd0  \x00cpu0:timer \x00\x00"))
	if len(n) != 3 || n[0] != "irq1: atkbd0" || n[1] != "cpu0:timer" || n[2] != "" {
		t.Errorf("%q", n)
	}
	kv := ParseKV("slot=31 function=6 dbsf=pci0:0:31:6 handle=\\_SB_.PCI0.GLAN")
	if kv["dbsf"] != "pci0:0:31:6" || kv["slot"] != "31" {
		t.Errorf("%v", kv)
	}
	if d, b, s, f, ok := ParseDBSF("pci1:2:3:4"); !ok || d != 1 || b != 2 || s != 3 || f != 4 {
		t.Error("dbsf")
	}
	for _, bad := range []string{"", "pci0:0:31", "usb0:1:2:3", "pci0:300:0:0", "pcix:0:0:0"} {
		if _, _, _, _, ok := ParseDBSF(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	if v, ok := ParseHex16("0x8086"); !ok || v != 0x8086 {
		t.Error("hex")
	}
	if cpus := DecodeCPUSet([]byte{0x81, 0x01}); len(cpus) != 3 || cpus[1] != 7 || cpus[2] != 8 {
		t.Errorf("%v", cpus)
	}
	name, d, err := DecodeIfMIBData(make([]byte, IfMIBDataSize))
	if err != nil || name != "" || d.MTU != 0 {
		t.Error(err)
	}
	if _, _, err := DecodeIfMIBData(make([]byte, 10)); !errors.Is(err, ErrMalformed) {
		t.Error("short ifmibdata accepted")
	}
}

func FuzzDecodePCIConf(f *testing.F) {
	f.Add(make([]byte, PCIConfSize))
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := DecodePCIConf(b)
		if err == nil && len(c.Driver) > PCIMaxNameLen {
			t.Fatal("driver name too long")
		}
	})
}

func FuzzParseDBSF(f *testing.F) {
	f.Add("pci0:0:31:6")
	f.Fuzz(func(t *testing.T, s string) { ParseDBSF(s) })
}

package hw

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/zombocoder/go-freebsd-hw/internal/abi"
	"github.com/zombocoder/go-freebsd-sysctl"
)

// paravirtualDrivers are NIC drivers for devices a hypervisor provides.
var paravirtualDrivers = map[string]bool{"vtnet": true, "hn": true, "xn": true, "vmx": true}

var trailingUnit = regexp.MustCompile(`^([a-z0-9_]*[a-z_])([0-9]+)$`)

func splitDriver(s string) (string, int, bool) {
	m := trailingUnit.FindStringSubmatch(s)
	if m == nil {
		return "", 0, false
	}
	n, err := strconv.Atoi(m[2])
	return m[1], n, err == nil
}

func (c *collector) network() error {
	ifs, err := c.h.plat.interfaces()
	if err != nil {
		return err
	}
	ifdata, ifdataErr := c.h.sys.Resolve(c.ctx, "net.link.generic.ifdata")
	if ifdataErr != nil {
		c.warn(DomainNetwork, "ifmib-unavailable", "", ifdataErr.Error(), "net.link.generic.ifdata")
	}
	single := c.singleDomain()
	for _, ifc := range ifs {
		if len(c.inv.Network) >= c.opts.MaxDevices {
			c.warn(DomainNetwork, "truncated", "", fmt.Sprintf("more than %d interfaces", c.opts.MaxDevices), "")
			break
		}
		n := NIC{
			Name:        ifc.Name,
			Index:       ifc.Index,
			MTU:         ifc.MTU,
			Up:          ifc.Flags&net.FlagUp != 0,
			Running:     ifc.Flags&net.FlagRunning != 0,
			Unit:        -1,
			Paravirtual: missing[bool](Unavailable, ""),
			Link:        missing[bool](Unavailable, ""),
			Media:       missing[string](Unavailable, ""),
			SpeedMbps:   missing[uint64](Unavailable, ""),
			NUMADomain:  missing[int](Unavailable, ""),
		}
		n.Queues = Queues{RX: missing[int](Unsupported, ""), TX: missing[int](Unsupported, "")}
		if len(ifc.HardwareAddr) > 0 {
			n.MAC = ifc.HardwareAddr.String()
		}

		var data abi.IfData
		haveData := false
		if ifdataErr == nil {
			if raw, err := c.h.sys.GetRawMIB(c.ctx, append(append([]int{}, ifdata...), ifc.Index, abi.IfDataGeneral)); err == nil {
				if _, d, err := abi.DecodeIfMIBData(raw); err == nil {
					data, haveData = d, true
				}
			}
			if raw, err := c.h.sys.GetRawMIB(c.ctx, append(append([]int{}, ifdata...), ifc.Index, abi.IfDataDriverName)); err == nil {
				if s, _, ok := strings.Cut(string(raw), "\x00"); ok || len(raw) > 0 {
					if drv, unit, ok := splitDriver(s); ok {
						n.Driver, n.Unit = drv, unit
					}
				}
			}
		}

		devNode := ""
		if n.Driver != "" {
			devNode = fmt.Sprintf("dev.%s.%d", n.Driver, n.Unit)
			if parent, err := c.str(devNode + ".%parent"); err == nil {
				n.Parent = parent
			} else {
				devNode = ""
			}
		}
		n.Kind = classify(ifc, data, haveData, devNode != "")
		if n.Kind == KindDevice {
			n.Paravirtual = known(paravirtualDrivers[n.Driver], "driver "+n.Driver)
			pciNode := c.pciAncestor(devNode)
			if pciNode != "" {
				loc, _ := c.str(pciNode + ".%location")
				dom, bus, slot, fn, _ := abi.ParseDBSF(abi.ParseKV(loc)["dbsf"])
				n.PCIAddress = pciAddress(dom, bus, slot, fn)
			}
			domNode := devNode
			if pciNode != "" {
				domNode = pciNode
			}
			switch v, err := c.anyInt(domNode + ".%domain"); {
			case err == nil:
				n.NUMADomain = known(int(v), domNode+".%domain")
			case single:
				n.NUMADomain = known(0, "single NUMA domain")
			}
			c.queues(&n)
		}
		switch {
		case n.PCIAddress != "":
			n.StableID = "pci:" + n.PCIAddress
		case n.MAC != "" && n.Kind == KindDevice:
			n.StableID = "mac:" + n.MAC
		default:
			n.StableID = "name:" + n.Name
		}

		c.linkAndMedia(&n, data, haveData)
		if n.SpeedMbps.State == Known && (n.Kind != KindDevice || n.Paravirtual.State == Known && *n.Paravirtual.Value) {
			// tap(4), vtnet(4) and friends report a made-up media rate.
			n.SpeedMbps.Source += " (nominal; not a capacity)"
		}
		c.capabilities(&n)
		c.inv.Network = append(c.inv.Network, n)
	}
	sort.Slice(c.inv.Network, func(i, j int) bool { return c.inv.Network[i].Name < c.inv.Network[j].Name })
	return nil
}

// pciAncestor returns the dev.<driver>.<unit> node of the device itself
// or of the nearest ancestor that sits on a PCI bus (its %location has a
// dbsf), or "". A vtnet(4) NIC, for example, hangs off virtio_pci(4).
func (c *collector) pciAncestor(node string) string {
	for depth := 0; depth < 4 && node != ""; depth++ {
		if loc, err := c.str(node + ".%location"); err == nil {
			if _, _, _, _, ok := abi.ParseDBSF(abi.ParseKV(loc)["dbsf"]); ok {
				return node
			}
		}
		parent, err := c.str(node + ".%parent")
		if err != nil || strings.HasPrefix(parent, "pci") && !strings.HasPrefix(parent, "pcib") {
			return "" // reached the bus without finding a PCI function
		}
		drv, unit, ok := splitDriver(parent)
		if !ok {
			return ""
		}
		node = fmt.Sprintf("dev.%s.%d", drv, unit)
	}
	return ""
}

func classify(ifc net.Interface, d abi.IfData, haveData, hasDevice bool) NICKind {
	if hasDevice {
		return KindDevice
	}
	if ifc.Flags&net.FlagLoopback != 0 {
		return KindLoopback
	}
	if haveData {
		switch d.Type {
		case abi.IFTLoop:
			return KindLoopback
		case abi.IFTL2VLAN:
			return KindVLAN
		case abi.IFTBridge:
			return KindBridge
		case abi.IFTLAGG:
			return KindLAGG
		case abi.IFTTunnel, abi.IFTGIF, abi.IFTSTF:
			return KindTunnel
		}
	}
	return KindVirtual
}

func (c *collector) linkAndMedia(n *NIC, d abi.IfData, haveData bool) {
	m, err := c.h.plat.ifMedia(n.Name)
	mediaOK := err == nil
	if !mediaOK {
		n.Media = missing[string](stateOf(err), "SIOCGIFMEDIA")
	}
	switch {
	case mediaOK && m.Status&abi.IFMAValid != 0:
		n.Link = known(m.Status&abi.IFMActive != 0, "SIOCGIFMEDIA")
	case haveData && d.LinkState == abi.LinkStateUp:
		n.Link = known(true, "if_data.ifi_link_state")
	case haveData && d.LinkState == abi.LinkStateDown:
		n.Link = known(false, "if_data.ifi_link_state")
	default:
		n.Link = missing[bool](Unknown, "if_data.ifi_link_state")
	}
	up, linkKnown := n.Link.Get()

	if mediaOK {
		if int(m.Active)&abi.IFMNMask == abi.IFMEther {
			sub := abi.EtherSubtype(m.Active)
			if em, ok := abi.EtherSubtypes[sub]; ok && up {
				n.Media = known(em.Name, "SIOCGIFMEDIA active")
				n.SpeedMbps = known(em.Mbps, "SIOCGIFMEDIA active")
				return
			}
			switch {
			case sub == abi.IFMNone || (linkKnown && !up):
				n.Media = known("none", "SIOCGIFMEDIA active")
			case sub == abi.IFMAuto:
				n.Media = known("autoselect", "SIOCGIFMEDIA active")
			default:
				n.Media = known(fmt.Sprintf("ethernet subtype %d", sub), "SIOCGIFMEDIA active")
			}
		} else {
			n.Media = missing[string](Unsupported, "SIOCGIFMEDIA: not Ethernet")
		}
	}
	switch {
	case linkKnown && !up:
		n.SpeedMbps = missing[uint64](Unknown, "link down")
	case haveData && d.Baudrate > 0 && up:
		// Driver-reported; for virtual NICs a nominal figure, not capacity.
		n.SpeedMbps = known(d.Baudrate/1_000_000, "if_data.ifi_baudrate")
	default:
		n.SpeedMbps = missing[uint64](Unknown, "")
	}
}

func (c *collector) capabilities(n *NIC) {
	sup, en, err := c.h.plat.ifCap(n.Name)
	if err != nil {
		n.Capabilities.State = stateOf(err)
		return
	}
	n.Capabilities = Capabilities{State: Known, Supported: capNames(sup), Enabled: capNames(en)}
}

func capNames(bits uint32) []string {
	var out []string
	for i := 0; i < 32; i++ {
		if bits&(1<<i) == 0 {
			continue
		}
		if i < len(abi.CapNames) && abi.CapNames[i] != "" {
			out = append(out, abi.CapNames[i])
		} else {
			out = append(out, "bit"+strconv.Itoa(i))
		}
	}
	return out
}

func (c *collector) queues(n *NIC) {
	for _, a := range c.h.adapters {
		if !a.Supports(c.ctx, c.h.sys, n.Driver, n.Unit) {
			continue
		}
		q, err := a.Collect(c.ctx, c.h.sys, n.Driver, n.Unit)
		if err != nil {
			c.warn(DomainNetwork, "queues-failed", n.Name, err.Error(), a.Name())
			continue
		}
		q.Adapter = a.Name()
		n.Queues = q
		return
	}
}

// QueueAdapter reads the queue layout of the NICs of one driver family.
// Adapters must only read sysctls the driver documents; they must not
// guess from interface names.
type QueueAdapter interface {
	Name() string
	Supports(ctx context.Context, s *sysctl.Client, driver string, unit int) bool
	Collect(ctx context.Context, s *sysctl.Client, driver string, unit int) (Queues, error)
}

// DefaultQueueAdapters returns the built-in adapters: iflib(4) drivers
// (em, igb, ix, ixl, ice, bnxt, ...) and vtnet(4).
func DefaultQueueAdapters() []QueueAdapter {
	return []QueueAdapter{IflibAdapter{}, VtnetAdapter{}}
}

// IflibAdapter reads dev.<driver>.<unit>.iflib.{rx,tx}qN, which every
// iflib(4) driver registers, and the CPU each RX queue is bound to.
type IflibAdapter struct{}

// Name implements QueueAdapter.
func (IflibAdapter) Name() string { return "iflib" }

// Supports implements QueueAdapter.
func (IflibAdapter) Supports(ctx context.Context, s *sysctl.Client, driver string, unit int) bool {
	ok, _ := s.Exists(ctx, fmt.Sprintf("dev.%s.%d.iflib.override_nrxqs", driver, unit))
	return ok
}

var iflibQueue = regexp.MustCompile(`\.iflib\.(rx|tx)q([0-9]+)\.`)

// Collect implements QueueAdapter.
func (IflibAdapter) Collect(ctx context.Context, s *sysctl.Client, driver string, unit int) (Queues, error) {
	prefix := fmt.Sprintf("dev.%s.%d.iflib", driver, unit)
	nodes, err := s.List(ctx, prefix)
	if err != nil {
		return Queues{}, err
	}
	rx, tx := map[int]bool{}, map[int]bool{}
	for _, n := range nodes {
		m := iflibQueue.FindStringSubmatch(n.Name)
		if m == nil {
			continue
		}
		q, _ := strconv.Atoi(m[2])
		if m[1] == "rx" {
			rx[q] = true
		} else {
			tx[q] = true
		}
	}
	if len(rx) == 0 && len(tx) == 0 {
		return Queues{}, errors.New("no iflib queues found")
	}
	out := Queues{RX: known(len(rx), prefix+".rxqN"), TX: known(len(tx), prefix+".txqN")}
	for i := 0; i < len(rx); i++ {
		cpu, err := s.GetInt(ctx, fmt.Sprintf("%s.rxq%d.cpu", prefix, i))
		if err != nil {
			out.RXCPUs = nil
			break
		}
		out.RXCPUs = append(out.RXCPUs, int(cpu))
	}
	return out, nil
}

// VtnetAdapter reads the active virtqueue pairs of vtnet(4).
type VtnetAdapter struct{}

// Name implements QueueAdapter.
func (VtnetAdapter) Name() string { return "vtnet" }

// Supports implements QueueAdapter.
func (VtnetAdapter) Supports(ctx context.Context, s *sysctl.Client, driver string, unit int) bool {
	if driver != "vtnet" {
		return false
	}
	ok, _ := s.Exists(ctx, fmt.Sprintf("dev.vtnet.%d.act_vq_pairs", unit))
	return ok
}

// Collect implements QueueAdapter.
func (VtnetAdapter) Collect(ctx context.Context, s *sysctl.Client, driver string, unit int) (Queues, error) {
	name := fmt.Sprintf("dev.vtnet.%d.act_vq_pairs", unit)
	v, err := s.Get(ctx, name)
	if err != nil {
		return Queues{}, err
	}
	n := int(v.Int)
	if !v.Kind.IsSigned() {
		n = int(v.Uint)
	}
	return Queues{RX: known(n, name), TX: known(n, name)}, nil
}

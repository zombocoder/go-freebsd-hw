package hw

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
)

// Parsers for the XML documents the kernel exposes. They are pure and
// bounded so they can be fuzzed.

const maxTopologyDepth = 16

type topoXML struct {
	Groups []topoGroupXML `xml:"group"`
}

type topoGroupXML struct {
	Level      int `xml:"level,attr"`
	CacheLevel int `xml:"cache-level,attr"`
	CPU        struct {
		Count int    `xml:"count,attr"`
		List  string `xml:",chardata"`
	} `xml:"cpu"`
	Flags struct {
		Flag []struct {
			Name string `xml:"name,attr"`
		} `xml:"flag"`
	} `xml:"flags"`
	Children struct {
		Groups []topoGroupXML `xml:"group"`
	} `xml:"children"`
}

// parseTopology parses kern.sched.topology_spec.
func parseTopology(doc []byte) (*CPUGroup, error) {
	var t topoXML
	if err := xml.Unmarshal(doc, &t); err != nil {
		return nil, fmt.Errorf("topology_spec: %w", err)
	}
	if len(t.Groups) != 1 {
		return nil, fmt.Errorf("topology_spec: %d root groups", len(t.Groups))
	}
	return convertGroup(t.Groups[0], 0)
}

func convertGroup(g topoGroupXML, depth int) (*CPUGroup, error) {
	if depth > maxTopologyDepth {
		return nil, fmt.Errorf("topology_spec: deeper than %d levels", maxTopologyDepth)
	}
	cpus, err := parseCPUList(g.CPU.List)
	if err != nil {
		return nil, err
	}
	if g.CPU.Count != len(cpus) {
		return nil, fmt.Errorf("topology_spec: group lists %d CPUs but counts %d", len(cpus), g.CPU.Count)
	}
	out := &CPUGroup{Level: g.Level, CacheLevel: g.CacheLevel, CPUs: cpus}
	for _, f := range g.Flags.Flag {
		out.Flags = append(out.Flags, f.Name)
	}
	for _, c := range g.Children.Groups {
		cg, err := convertGroup(c, depth+1)
		if err != nil {
			return nil, err
		}
		out.Children = append(out.Children, cg)
	}
	return out, nil
}

func parseCPUList(s string) ([]int, error) {
	var out []int
	for _, f := range strings.Split(s, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 || n > 1<<16 {
			return nil, fmt.Errorf("topology_spec: bad CPU %q", f)
		}
		out = append(out, n)
	}
	return out, nil
}

// HasFlag reports whether the group carries a topology flag.
func (g *CPUGroup) HasFlag(name string) bool {
	for _, f := range g.Flags {
		if f == name {
			return true
		}
	}
	return false
}

type geomMesh struct {
	Classes []struct {
		Name  string `xml:"name"`
		Geoms []struct {
			Name      string `xml:"name"`
			Providers []struct {
				Name       string `xml:"name"`
				MediaSize  uint64 `xml:"mediasize"`
				SectorSize uint32 `xml:"sectorsize"`
				StripeSize uint64 `xml:"stripesize"`
				Config     struct {
					Items []struct {
						XMLName xml.Name
						Value   string `xml:",chardata"`
					} `xml:",any"`
				} `xml:"config"`
			} `xml:"provider"`
		} `xml:"geom"`
	} `xml:"class"`
}

// parseDisks extracts the providers of the GEOM DISK class from
// kern.geom.confxml. Only whole disks are returned, so partitions,
// mirrors and ZFS volumes are never double-counted.
func parseDisks(doc []byte, serials bool) ([]Disk, error) {
	var m geomMesh
	if err := xml.Unmarshal(doc, &m); err != nil {
		return nil, fmt.Errorf("geom confxml: %w", err)
	}
	var out []Disk
	for _, c := range m.Classes {
		if c.Name != "DISK" {
			continue
		}
		for _, g := range c.Geoms {
			for _, p := range g.Providers {
				d := Disk{
					Name:         p.Name,
					MediaSize:    p.MediaSize,
					SectorSize:   p.SectorSize,
					StripeSize:   p.StripeSize,
					Ident:        missing[string](Unavailable, "kern.geom.confxml"),
					RotationRate: missing[int](Unavailable, "kern.geom.confxml"),
				}
				for _, it := range p.Config.Items {
					v := strings.TrimSpace(it.Value)
					switch it.XMLName.Local {
					case "descr":
						d.Description = v
					case "ident":
						switch {
						case v == "" || v == "(null)":
						case serials:
							d.Ident = known(v, "kern.geom.confxml")
						default:
							d.Ident = missing[string](Denied, "omitted; set IncludeSerials")
						}
					case "rotationrate":
						if n, err := strconv.Atoi(v); err == nil {
							d.RotationRate = known(n, "kern.geom.confxml")
						} else {
							d.RotationRate = missing[int](Unknown, "kern.geom.confxml")
						}
					}
				}
				out = append(out, d)
			}
		}
	}
	return out, nil
}

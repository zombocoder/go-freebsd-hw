// Command hwctl is a diagnostic client of go-freebsd-hw. It only reads.
//
//	hwctl discover [--json] [--redact] [--serials] [--domains cpu,network,...]
//	hwctl cpu [--topology]
//	hwctl network [--interface NAME]
//	hwctl pci
//	hwctl storage [--serials]
//	hwctl validate --requirements FILE [--inventory FILE]
//
// discover --json prints the full inventory; --redact replaces MAC
// addresses and serials, for sharing in bug reports. validate exits 0 on
// pass, 1 on fail and 3 on indeterminate.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/zombocoder/go-freebsd-hw"
)

const usage = `usage:
  hwctl discover [--json] [--redact] [--serials] [--domains cpu,network,...]
  hwctl cpu [--topology]
  hwctl network [--interface NAME]
  hwctl pci
  hwctl storage [--serials]
  hwctl validate --requirements FILE [--inventory FILE]
`

var errUsage = errors.New("bad usage")

type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit %d", int(e)) }

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := run(ctx, os.Args[1:], os.Stdout, nil)
	var code exitCode
	switch {
	case err == nil:
	case errors.As(err, &code):
		os.Exit(int(code))
	case errors.Is(err, errUsage):
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	default:
		fmt.Fprintln(os.Stderr, "hwctl:", err)
		os.Exit(1)
	}
}

// discoverer is the part of *hw.Client the CLI uses.
type discoverer interface {
	Discover(context.Context, hw.DiscoverOptions) (hw.Inventory, error)
}

func run(ctx context.Context, args []string, out io.Writer, d discoverer) error {
	if len(args) == 0 {
		return errUsage
	}
	cmd, rest := args[0], args[1:]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "print JSON")
	redact := fs.Bool("redact", false, "replace MAC addresses and serials")
	serials := fs.Bool("serials", false, "include disk serial numbers")
	domains := fs.String("domains", "", "comma-separated domains")
	topology := fs.Bool("topology", false, "print the scheduler topology")
	iface := fs.String("interface", "", "only this interface")
	reqFile := fs.String("requirements", "", "requirements JSON")
	invFile := fs.String("inventory", "", "inventory JSON (default: discover now)")
	if err := fs.Parse(rest); err != nil || fs.NArg() != 0 {
		return errUsage
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")

	get := func(opts hw.DiscoverOptions) (hw.Inventory, error) {
		if d == nil {
			c, err := hw.New()
			if err != nil {
				return hw.Inventory{}, err
			}
			defer c.Close()
			d = c
		}
		inv, err := d.Discover(ctx, opts)
		if err != nil {
			return inv, err
		}
		for _, w := range inv.Warnings {
			fmt.Fprintf(os.Stderr, "hwctl: warning: %s: %s %s\n", w.Domain, w.Subject, w.Message)
		}
		if *redact {
			inv = inv.Redacted()
		}
		return inv, nil
	}
	only := func(ds ...hw.Domain) hw.DiscoverOptions {
		return hw.DiscoverOptions{Domains: ds, IncludeSerials: *serials}
	}

	switch cmd {
	case "discover":
		opts := hw.DiscoverOptions{IncludeSerials: *serials}
		if *domains != "" {
			for _, s := range strings.Split(*domains, ",") {
				opts.Domains = append(opts.Domains, hw.Domain(strings.TrimSpace(s)))
			}
		}
		inv, err := get(opts)
		if err != nil {
			return err
		}
		if *asJSON {
			return enc.Encode(inv)
		}
		printSummary(out, inv)
		return nil

	case "cpu":
		inv, err := get(only(hw.DomainCPU))
		if err != nil {
			return err
		}
		c := inv.CPU
		cores, _ := c.Cores.Get()
		tpc, _ := c.ThreadsPerCore.Get()
		usable, _ := c.Usable.Get()
		fmt.Fprintf(out, "%s\n  logical %d, cores %d, threads/core %d, usable %d, NUMA domains %d\n  features: %s\n",
			c.Model, c.Logical, cores, tpc, len(usable), c.NUMADomains, strings.Join(c.Features, " "))
		if *topology && c.Topology != nil {
			printGroup(out, c.Topology, 1)
		}
		return nil

	case "network":
		inv, err := get(only(hw.DomainNetwork))
		if err != nil {
			return err
		}
		for _, n := range inv.Network {
			if *iface != "" && n.Name != *iface {
				continue
			}
			printNIC(out, n)
		}
		return nil

	case "pci":
		inv, err := get(only(hw.DomainPCI))
		if err != nil {
			return err
		}
		for _, p := range inv.PCI {
			drv := "none"
			if p.Driver != "" {
				drv = fmt.Sprintf("%s%d", p.Driver, p.Unit)
			}
			fmt.Fprintf(out, "%-18s %-10s class=%02x%02x%02x vendor=0x%04x device=0x%04x\n", p.Address, drv, p.Class, p.Subclass, p.ProgIF, p.Vendor, p.Device)
		}
		return nil

	case "storage":
		inv, err := get(only(hw.DomainStorage))
		if err != nil {
			return err
		}
		for _, s := range inv.Storage {
			ident, _ := s.Ident.Get()
			fmt.Fprintf(out, "%-8s %8.1f GiB sector %d stripe %d %s %s\n", s.Name, float64(s.MediaSize)/(1<<30), s.SectorSize, s.StripeSize, s.Description, ident)
		}
		return nil

	case "validate":
		if *reqFile == "" {
			return errUsage
		}
		var req hw.Requirements
		if err := readJSON(*reqFile, &req); err != nil {
			return err
		}
		var inv hw.Inventory
		if *invFile != "" {
			if err := readJSON(*invFile, &inv); err != nil {
				return err
			}
		} else {
			var err error
			if inv, err = get(hw.DiscoverOptions{}); err != nil {
				return err
			}
		}
		v := hw.ValidateRequirements(inv, req)
		if err := enc.Encode(v); err != nil {
			return err
		}
		switch v.Verdict {
		case hw.Fail:
			return exitCode(1)
		case hw.Indeterminate:
			return exitCode(3)
		}
		return nil
	}
	return errUsage
}

func readJSON(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	dec := json.NewDecoder(io.LimitReader(f, 64<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func printSummary(out io.Writer, inv hw.Inventory) {
	s := inv.System
	ul, _ := s.Userland.Get()
	fmt.Fprintf(out, "FreeBSD %s (userland %s) %s, %s", s.KernelRelease, ul, s.MachineArch, s.Virtualization)
	if s.VMGuest != "" && s.VMGuest != "none" {
		fmt.Fprintf(out, " (%s)", s.VMGuest)
	}
	fmt.Fprintln(out)
	usable, _ := inv.CPU.Usable.Get()
	fmt.Fprintf(out, "CPU: %s, %d logical, %d usable\n", inv.CPU.Model, inv.CPU.Logical, len(usable))
	fmt.Fprintf(out, "Memory: %.1f GiB\n", float64(inv.Memory.Physical)/(1<<30))
	fmt.Fprintf(out, "PCI functions: %d\n", len(inv.PCI))
	for _, n := range inv.Network {
		if n.Kind == hw.KindDevice {
			printNIC(out, n)
		}
	}
	for _, d := range inv.Storage {
		fmt.Fprintf(out, "Disk %s: %.1f GiB %s\n", d.Name, float64(d.MediaSize)/(1<<30), d.Description)
	}
	fmt.Fprintf(out, "Crypto: CPU %s; kernel drivers %s\n", strings.Join(inv.Crypto.Instructions, " "), strings.Join(inv.Crypto.KernelDrivers, " "))
}

func obs[T any](o hw.Observation[T]) string {
	if v, ok := o.Get(); ok {
		return fmt.Sprint(v)
	}
	return string(o.State)
}

func printNIC(out io.Writer, n hw.NIC) {
	fmt.Fprintf(out, "%s (%s", n.Name, n.Kind)
	if n.Driver != "" {
		fmt.Fprintf(out, ", %s%d", n.Driver, n.Unit)
	}
	if n.PCIAddress != "" {
		fmt.Fprintf(out, ", %s", n.PCIAddress)
	}
	fmt.Fprintf(out, ") id=%s\n  link %s, media %s, speed %s Mb/s, mtu %d, queues rx %s tx %s\n  supported: %s\n  enabled:   %s\n",
		n.StableID, obs(n.Link), obs(n.Media), obs(n.SpeedMbps), n.MTU, obs(n.Queues.RX), obs(n.Queues.TX),
		strings.Join(n.Capabilities.Supported, ","), strings.Join(n.Capabilities.Enabled, ","))
}

func printGroup(out io.Writer, g *hw.CPUGroup, depth int) {
	fmt.Fprintf(out, "%sgroup level %d cache %d cpus %v %s\n", strings.Repeat("  ", depth), g.Level, g.CacheLevel, g.CPUs, strings.Join(g.Flags, ","))
	for _, c := range g.Children {
		printGroup(out, c, depth+1)
	}
}

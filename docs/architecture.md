# Architecture

```
hw (pure Go)                    Discover, domains, Observation, validation
 ├── platform (interface)       what the collectors need from the OS
 │    └── platform_freebsd.go   wraps internal/native, net.Interfaces, os.ReadFile, x/sys/cpu
 ├── go-freebsd-sysctl          every sysctl read
 └── internal/abi (pure Go)     constants, layouts, decoders; fuzzed
internal/native (FreeBSD only)  PCIOCGETCONF, SIOCGIFCAP, SIOCGIFMEDIA, cpuset_getaffinity, CPUID
```

Only `internal/native` makes raw system calls. Everything else builds and
tests on any OS: the unit tests replace the platform with a fake and
sysctl with the in-memory `sysctltest` tree loaded with real fixtures.

## Sources

| Domain | Source |
|---|---|
| System | `kern.osrelease`, `kern.osreldate`, `kern.ident`, `hw.machine(_arch)`, `kern.vm_guest`, `machdep.bootmethod`; userland from `USERLAND_VERSION` in `/bin/freebsd-version` (read, never run) |
| CPU | `hw.model`, `hw.ncpu`, `kern.smp.*`, `vm.ndomains`, `kern.sched.topology_spec` (XML), `cpuset_getaffinity(CPU_WHICH_PID, -1)`, CPUID vendor, `golang.org/x/sys/cpu` |
| Memory | `hw.physmem`, `hw.realmem`, `hw.pagesize`, `vm.stats.vm.v_{free,inactive}_count`, `vm.domain.N.stats.free_count` |
| PCI | `/dev/pci` `PCIOCGETCONF` in pages of 64, restarted on `PCI_GETCONF_LIST_CHANGED`; fallback `dev.*.%location` and `%pnpinfo` |
| Network | `net.Interfaces`, ifmib `net.link.generic.ifdata.<idx>.{general,drivername}`, `dev.<drv>.<unit>.{%parent,%location,%domain}`, `SIOCGIFMEDIA`, `SIOCGIFCAP`, queue adapters |
| Storage | `kern.geom.confxml`, class `DISK` providers only |
| Interrupts | `hw.intrnames`, `hw.intrcnt`, `cpuset_getaffinity(CPU_WHICH_IRQ)` |
| Crypto | CPU features, attached `aesni`/`armv8crypto`/`ossl`/`qat`/`ccp`/`safexcel`/`padlock`/`cryptocteon` drivers, `kern.ipc.tls.enable` |

## Rules the collectors follow

- A domain fails as a whole only when its primary source fails; missing
  secondary facts become `Observation`s with a state and a warning.
- Link state prefers `SIOCGIFMEDIA` (`IFM_AVALID`), then `ifi_link_state`.
  Speed comes from the active media subtype; `ifi_baudrate` is used only
  with link up, and for non-hardware or paravirtual NICs the source says
  the figure is nominal. Link down means speed `unknown`.
- A NIC is a `device` only if `dev.<driver>.<unit>` exists. Other kinds
  come from the interface type, never from its name.
- Stable IDs: `pci:<address>`, else `mac:<address>` for device NICs, else
  `name:<interface>`.
- Every XML document is bounded in depth and checked for consistency
  (topology CPU counts) before use.
- Results are sorted (PCI by address, NICs and disks by name) so JSON is
  deterministic.

# Compatibility

Support is per FreeBSD release and architecture, and only after the
native qualification below passes on it. The ABI gate compares every
ioctl number, size and offset with the installed headers.

| Release | Arch | ABI gate | Native oracle tests | Evidence |
|---|---|---|---|---|
| 15.1-RELEASE-p8 | amd64 | pass | pass | [tests/results/15.1-RELEASE-p8/amd64](../tests/results/15.1-RELEASE-p8/amd64/qualification.json) |
| 15.1-RELEASE | arm64 | — | — | builds (`CGO_ENABLED=0`); unqualified |
| 14.5-RELEASE | amd64 | CI | CI | runs in CI; no stored evidence yet |

## Platform assumptions

- `struct pci_conf` is 128 bytes and `struct pci_conf_io` 48 on LP64;
  the ABI gate checks both and every offset used.
- FreeBSD 15 added `pd_numa_domain` to `struct pci_conf` and a new
  `PCIOCGETCONF` (`'p', 10`). On FreeBSD 14 the library falls back to the
  old request (`'p', 5`, 48-byte entries) and reports PCI NUMA domains as
  unavailable; the ABI gate picks the expected layout from the headers.
- `cpuset_t` is 1024 bits (`CPU_SETSIZE`); `cpuset_getaffinity` is
  system call 487.
- Ethernet media subtypes above 31 use the `IFM_ETH_XTYPE` bits; the
  gate checks a split subtype end to end.

## Qualifying a release

1. On the target machine: `make test-unit` (the ABI gate and native
   oracle tests), as an ordinary user.
2. Store the evidence as `tests/results/<release>/<arch>/qualification.json`
   (versions, header hashes, results), with no host names, addresses,
   MACs or serials.
3. Add the row above.

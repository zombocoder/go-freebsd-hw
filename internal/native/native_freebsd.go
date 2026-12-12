//go:build freebsd

package native

import (
	"encoding/binary"
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/zombocoder/go-freebsd-hw/internal/abi"
)

// pciConfIO mirrors struct pci_conf_io on LP64. TestHeaderLayout checks
// its size and offsets against <sys/pciio.h>.
type pciConfIO struct {
	PatBufLen   uint32
	NumPatterns uint32
	Patterns    unsafe.Pointer
	MatchBufLen uint32
	NumMatches  uint32
	Matches     unsafe.Pointer
	Offset      uint32
	Generation  uint32
	Status      uint32
	_           uint32
}

// PCIConfIOLayout returns sizeof and the field offsets of pciConfIO, for
// the ABI test.
func PCIConfIOLayout() (size uintptr, offsets map[string]uintptr) {
	var c pciConfIO
	return unsafe.Sizeof(c), map[string]uintptr{
		"pat_buf_len": unsafe.Offsetof(c.PatBufLen), "num_patterns": unsafe.Offsetof(c.NumPatterns),
		"patterns": unsafe.Offsetof(c.Patterns), "match_buf_len": unsafe.Offsetof(c.MatchBufLen),
		"num_matches": unsafe.Offsetof(c.NumMatches), "matches": unsafe.Offsetof(c.Matches),
		"offset": unsafe.Offsetof(c.Offset), "generation": unsafe.Offsetof(c.Generation),
		"status": unsafe.Offsetof(c.Status),
	}
}

func ioctl(fd int, req uintptr, arg unsafe.Pointer) error {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(arg))
	if e != 0 {
		return e
	}
	return nil
}

// ErrListChanged means the PCI device list kept changing while it was read.
var ErrListChanged = errors.New("PCI device list kept changing")

// PCIConfs lists every PCI function through /dev/pci, a page at a time.
// If the list changes during the walk it starts over, up to maxRestarts
// times. maxDevices bounds the result.
func PCIConfs(maxDevices, maxRestarts int) ([]abi.PCIConf, error) {
	fd, err := syscall.Open("/dev/pci", syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer syscall.Close(fd)

	// FreeBSD 15 first; a FreeBSD 14 kernel does not know that request
	// and, for a read-only descriptor, refuses it with EPERM.
	out, err := pciConfs(fd, abi.PCIOCGETCONF, abi.PCIConfSize, maxDevices, maxRestarts)
	if err == syscall.EPERM || err == syscall.ENOTTY || err == syscall.EINVAL {
		out, err = pciConfs(fd, abi.PCIOCGETCONF14, abi.PCIConf14Size, maxDevices, maxRestarts)
	}
	return out, err
}

func pciConfs(fd int, req uintptr, size, maxDevices, maxRestarts int) ([]abi.PCIConf, error) {
	const page = 64
	buf := make([]byte, page*size)
restart:
	for attempt := 0; ; attempt++ {
		var out []abi.PCIConf
		io := pciConfIO{MatchBufLen: uint32(len(buf)), Matches: unsafe.Pointer(&buf[0])}
		for {
			var p runtime.Pinner
			p.Pin(&buf[0])
			err := ioctl(fd, req, unsafe.Pointer(&io))
			p.Unpin()
			if err != nil {
				return nil, err
			}
			switch io.Status {
			case abi.PCIGetConfListChanged:
				if attempt >= maxRestarts {
					return nil, ErrListChanged
				}
				continue restart
			case abi.PCIGetConfError:
				return nil, syscall.EIO
			}
			if io.NumMatches > page {
				return nil, abi.ErrMalformed
			}
			for i := 0; i < int(io.NumMatches); i++ {
				c, err := abi.DecodePCIConf(buf[i*size : (i+1)*size])
				if err != nil {
					return nil, err
				}
				out = append(out, c)
				if len(out) > maxDevices {
					return out[:maxDevices], syscall.E2BIG
				}
			}
			if io.Status == abi.PCIGetConfLastDevice {
				return out, nil
			}
			if io.Status != abi.PCIGetConfMoreDevs {
				return nil, abi.ErrMalformed
			}
		}
	}
}

func ifSocket() (int, error) {
	return syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
}

func putName(b []byte, name string) error {
	if len(name) == 0 || len(name) >= abi.IfNameSize {
		return syscall.EINVAL
	}
	copy(b, name)
	return nil
}

// IfCap returns the supported (ifr_reqcap) and enabled (ifr_curcap)
// capability bits of an interface.
func IfCap(name string) (supported, enabled uint32, err error) {
	fd, err := ifSocket()
	if err != nil {
		return 0, 0, err
	}
	defer syscall.Close(fd)
	var req [abi.IfreqSize]byte
	if err := putName(req[:], name); err != nil {
		return 0, 0, err
	}
	if err := ioctl(fd, abi.SIOCGIFCAP, unsafe.Pointer(&req[0])); err != nil {
		return 0, 0, err
	}
	return binary.NativeEndian.Uint32(req[16:]), binary.NativeEndian.Uint32(req[20:]), nil
}

// IfMedia returns the current and active media words and the status.
func IfMedia(name string) (abi.Media, error) {
	fd, err := ifSocket()
	if err != nil {
		return abi.Media{}, err
	}
	defer syscall.Close(fd)
	var req [abi.IfMediaReqLen]byte // ifm_count 0 and ifm_ulist NULL: no list
	if err := putName(req[:], name); err != nil {
		return abi.Media{}, err
	}
	if err := ioctl(fd, abi.SIOCGIFMEDIA, unsafe.Pointer(&req[0])); err != nil {
		return abi.Media{}, err
	}
	le := binary.NativeEndian
	return abi.Media{
		Current: int32(le.Uint32(req[16:])),
		Status:  int32(le.Uint32(req[24:])),
		Active:  int32(le.Uint32(req[28:])),
	}, nil
}

// Affinity returns the CPUs in the affinity set of a process (which =
// CPU_WHICH_PID, id -1 for the caller) or an IRQ (CPU_WHICH_IRQ).
func Affinity(which int, id int64) ([]int, error) {
	var set [abi.CPUSetBytes]byte
	_, _, e := syscall.Syscall6(abi.SysCPUSetGetAffinity,
		abi.CPULevelWhich, uintptr(which), uintptr(id),
		uintptr(len(set)), uintptr(unsafe.Pointer(&set[0])), 0)
	if e != 0 {
		return nil, e
	}
	return abi.DecodeCPUSet(set[:]), nil
}

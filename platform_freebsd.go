//go:build freebsd

package hw

import (
	"net"
	"os"

	"github.com/zombocoder/go-freebsd-hw/internal/abi"
	"github.com/zombocoder/go-freebsd-hw/internal/native"
)

type nativeImpl struct{}

func nativePlatform() (platform, error) { return nativeImpl{}, nil }

func (nativeImpl) pciConfs(max int) ([]abi.PCIConf, error)   { return native.PCIConfs(max, 3) }
func (nativeImpl) interfaces() ([]net.Interface, error)      { return net.Interfaces() }
func (nativeImpl) ifCap(name string) (uint32, uint32, error) { return native.IfCap(name) }
func (nativeImpl) ifMedia(name string) (abi.Media, error)    { return native.IfMedia(name) }
func (nativeImpl) affinity(which int, id int64) ([]int, error) {
	return native.Affinity(which, id)
}
func (nativeImpl) cpuVendor() string                 { return native.CPUVendor() }
func (nativeImpl) cpuFeatures() []string             { return hostCPUFeatures() }
func (nativeImpl) readFile(p string) ([]byte, error) { return os.ReadFile(p) }

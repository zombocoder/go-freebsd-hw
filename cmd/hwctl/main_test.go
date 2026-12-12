package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zombocoder/go-freebsd-hw"
)

type fake struct{ inv hw.Inventory }

func (f fake) Discover(context.Context, hw.DiscoverOptions) (hw.Inventory, error) { return f.inv, nil }

func inventory() hw.Inventory {
	cpus := []int{0, 1}
	return hw.Inventory{
		Domains: []hw.DomainStatus{{Domain: hw.DomainCPU, Collected: true}, {Domain: hw.DomainNetwork, Collected: true}},
		CPU:     hw.CPUInfo{Model: "Test CPU", Logical: 2, Usable: hw.Observation[[]int]{Value: &cpus, State: hw.Known}},
		Network: []hw.NIC{{Name: "em0", Kind: hw.KindDevice, Driver: "em", MAC: "00:11:22:33:44:55", StableID: "mac:00:11:22:33:44:55"}},
	}
}

func TestDiscoverRedact(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"discover", "--json", "--redact"}, &out, fake{inventory()}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "00:11:22") || !strings.Contains(out.String(), "redacted") {
		t.Errorf("not redacted: %s", out.String())
	}
}

func TestValidateExitCodes(t *testing.T) {
	dir := t.TempDir()
	write := func(name, s string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(s), 0o600)
		return p
	}
	pass := write("pass.json", `{"min_usable_cpus": 2}`)
	fail := write("fail.json", `{"min_usable_cpus": 4}`)
	ind := write("ind.json", `{"min_disks": 1}`)
	f := fake{inventory()}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"validate", "--requirements", pass}, &out, f); err != nil {
		t.Errorf("pass: %v", err)
	}
	var code exitCode
	if err := run(context.Background(), []string{"validate", "--requirements", fail}, &out, f); !errors.As(err, &code) || code != 1 {
		t.Errorf("fail: %v", err)
	}
	if err := run(context.Background(), []string{"validate", "--requirements", ind}, &out, f); !errors.As(err, &code) || code != 3 {
		t.Errorf("indeterminate: %v", err)
	}
	bad := write("bad.json", `{"min_cpus": 2}`)
	if err := run(context.Background(), []string{"validate", "--requirements", bad}, &out, f); err == nil {
		t.Error("unknown field accepted")
	}
	if err := run(context.Background(), []string{"bogus"}, &out, f); !errors.Is(err, errUsage) {
		t.Errorf("bogus: %v", err)
	}
}

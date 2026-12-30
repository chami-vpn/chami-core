package net_test

import (
	"testing"

	. "github.com/xtls/xray-core/common/net"
)

func TestPortRangeContains(t *testing.T) {
	portRange := &PortRange{
		From: 53,
		To:   53,
	}

	if !portRange.Contains(Port(53)) {
		t.Error("expected port range containing 53, but actually not")
	}
}

func TestPortListPortsDeduplicatesAndBounds(t *testing.T) {
	ranges := make([]*PortRange, 0, 502)
	ranges = append(ranges, &PortRange{From: 4294967295, To: 4294967295}) // must not wrap
	ranges = append(ranges, &PortRange{From: 100, To: 50})                // reversed, ignored
	for range 500 {
		ranges = append(ranges, &PortRange{From: 0, To: 65535})
	}
	ports := (&PortList{Range: ranges}).Ports()
	if len(ports) != 65536 {
		t.Fatalf("len(Ports) = %d, want 65536", len(ports))
	}
}

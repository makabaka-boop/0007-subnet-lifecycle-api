// Package ipam implements pure IPv4 CIDR computation with no external
// dependencies beyond the standard library.
package ipam

import (
	"fmt"
	"net/netip"

	"subnet-lifecycle/internal/domain"
)

// maxIPv4Prefix is the maximum meaningful prefix for IPv4 (/32).
const maxIPv4Prefix = 32

const smallSubnetBatch = 16

// SubnetSet owns the calculated prefixes for one split operation.
type SubnetSet struct {
	prefixes   []netip.Prefix
	recyclable bool
}

// NewSubnetSet calculates every newPrefix-sized subnet covering parent.
func NewSubnetSet(parent netip.Prefix, newPrefixLen int) (SubnetSet, error) {
	if newPrefixLen <= parent.Bits() {
		return SubnetSet{}, domain.NewError(domain.CodeInvalidPrefix,
			fmt.Sprintf("new_prefix %d must be greater than parent prefix %d", newPrefixLen, parent.Bits()))
	}
	if newPrefixLen > maxIPv4Prefix {
		return SubnetSet{}, domain.NewError(domain.CodePrefixOutOfRange,
			fmt.Sprintf("new_prefix %d exceeds /%d", newPrefixLen, maxIPv4Prefix))
	}
	count := 1 << (newPrefixLen - parent.Bits())
	set := SubnetSet{
		prefixes:   make([]netip.Prefix, count),
		recyclable: count > smallSubnetBatch,
	}
	addr := parent.Addr()
	step := 1 << (maxIPv4Prefix - newPrefixLen)
	for i := range set.prefixes {
		set.prefixes[i] = netip.PrefixFrom(addr, newPrefixLen)
		for s := 0; s < step; s++ {
			addr = addr.Next()
		}
	}
	return set, nil
}

// Len reports the number of prefixes in the set.
func (s SubnetSet) Len() int { return len(s.prefixes) }

// At returns one calculated prefix.
func (s SubnetSet) At(i int) netip.Prefix { return s.prefixes[i] }

// Release clears storage held by the set.
func (s *SubnetSet) Release() {
	if s.recyclable {
		clear(s.prefixes)
	}
	s.prefixes = nil
}

// Parse normalizes a CIDR string and returns its prefix, network address,
// broadcast address and usable host capacity. The input must be a valid
// IPv4 CIDR whose host bits are zero (a strictly canonical network address).
func Parse(cidr string) (prefixLen int, networkAddr, broadcastAddr string, capacity int64, err error) {
	p, err := netip.ParsePrefix(cidr)
	if err != nil {
		return 0, "", "", 0, domain.NewError(domain.CodeInvalidCIDR, "invalid CIDR: "+cidr)
	}
	if !p.Addr().Is4() {
		return 0, "", "", 0, domain.NewError(domain.CodeInvalidCIDR, "CIDR must be IPv4: "+cidr)
	}
	// Require canonical form: host bits must be zero.
	if p.Masked() != p {
		return 0, "", "", 0, domain.NewError(domain.CodeInvalidCIDR, "CIDR has non-zero host bits: "+cidr)
	}
	prefixLen = p.Bits()
	networkAddr = p.Addr().String()
	broadcastAddr = broadcast(p)
	capacity = capacityOf(prefixLen)
	return prefixLen, networkAddr, broadcastAddr, capacity, nil
}

// Normalize returns the canonical CIDR string (network address / prefix).
func Normalize(cidr string) (string, error) {
	p, err := netip.ParsePrefix(cidr)
	if err != nil {
		return "", domain.NewError(domain.CodeInvalidCIDR, "invalid CIDR: "+cidr)
	}
	if !p.Addr().Is4() {
		return "", domain.NewError(domain.CodeInvalidCIDR, "CIDR must be IPv4: "+cidr)
	}
	if p.Masked() != p {
		return "", domain.NewError(domain.CodeInvalidCIDR, "CIDR has non-zero host bits: "+cidr)
	}
	return p.Masked().String(), nil
}

// Contains reports whether outer fully contains inner (inner's address space
// is a subset of outer's).
func Contains(outer, inner netip.Prefix) bool {
	return outer.Bits() <= inner.Bits() && outer.Contains(inner.Addr())
}

// Overlaps reports whether two prefixes share any address.
func Overlaps(a, b netip.Prefix) bool {
	return a.Overlaps(b)
}

// Subnets returns the complete set of newPrefixLen-sized subnets that exactly
// cover the given parent. It requires newPrefixLen > parent.Bits().
func Subnets(parent netip.Prefix, newPrefixLen int) ([]netip.Prefix, error) {
	set, err := NewSubnetSet(parent, newPrefixLen)
	if err != nil {
		return nil, err
	}
	defer set.Release()
	out := make([]netip.Prefix, set.Len())
	for i := range out {
		out[i] = set.At(i)
	}
	return out, nil
}

// PrefixOf parses a CIDR into a netip.Prefix, requiring canonical IPv4.
func PrefixOf(cidr string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(cidr)
	if err != nil {
		return netip.Prefix{}, domain.NewError(domain.CodeInvalidCIDR, "invalid CIDR: "+cidr)
	}
	if !p.Addr().Is4() {
		return netip.Prefix{}, domain.NewError(domain.CodeInvalidCIDR, "CIDR must be IPv4: "+cidr)
	}
	if p.Masked() != p {
		return netip.Prefix{}, domain.NewError(domain.CodeInvalidCIDR, "CIDR has non-zero host bits: "+cidr)
	}
	return p.Masked(), nil
}

func broadcast(p netip.Prefix) string {
	addr := p.Addr().As4()
	hostBits := maxIPv4Prefix - p.Bits()
	var mask uint32 = 0xffffffff << hostBits
	// Compute broadcast by setting all host bits.
	for i := range addr {
		shift := 24 - i*8
		addr[i] |= byte((^mask) >> shift)
	}
	return netip.AddrFrom4(addr).String()
}

func capacityOf(prefixLen int) int64 {
	hostBits := maxIPv4Prefix - prefixLen
	switch {
	case hostBits <= 0:
		return 0
	case hostBits == 1:
		return 2
	case hostBits == 2:
		return 2
	default:
		return (1 << hostBits) - 2
	}
}

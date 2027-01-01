package launcher

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/netip"
	"sync"
)

// Room for a run, the bridge and a dozen containers of the platform.
const subnetBits = 28

type subnets struct {
	all   netip.Prefix
	count int

	mu   sync.Mutex
	used map[int]bool
}

func newSubnets(all netip.Prefix) (*subnets, error) {
	if !all.IsValid() || !all.Addr().Is4() || all.Bits() > subnetBits || all.Bits() < 8 {
		return nil, fmt.Errorf("%q is no IPv4 subnet from /8 to /%d", all, subnetBits)
	}
	return &subnets{all: all.Masked(), count: 1 << (subnetBits - all.Bits()), used: map[int]bool{}}, nil
}

func (s *subnets) take() (subnet netip.Prefix, giveBack func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.used) == s.count {
		return netip.Prefix{}, nil, errors.New("launcher.run_subnets has no room for another run")
	}
	// Not the first that is free: a tool could tell from its own address how many runs of others there are.
	number := rand.IntN(s.count)
	for s.used[number] {
		number = (number + 1) % s.count
	}
	s.used[number] = true
	first := binary.BigEndian.Uint32(s.all.Addr().AsSlice()) + uint32(number)<<(32-subnetBits)
	address := netip.AddrFrom4([4]byte(binary.BigEndian.AppendUint32(nil, first)))
	return netip.PrefixFrom(address, subnetBits), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.used, number)
	}, nil
}

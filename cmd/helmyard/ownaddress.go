package main

import (
	"cmp"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// ownAddress is one of this machine on a network.
type ownAddress struct {
	ip        netip.Addr
	inter     string // the network interface
	isVirtual bool
}

// virtual are names of interfaces that programs make for containers and machines inside this one.
var virtual = regexp.MustCompile(`^(docker|br-|virbr|veth|vnet|cni|flannel|cali|cilium|kube|lxcbr|lxdbr|incusbr|podman|vmnet|vboxnet|bridge[0-9])`)

// interfaces is where Linux describes them. Another system has no such folder.
const interfaces = "/sys/class/net"

// isInner says that an interface leads only to containers or machines in this one. For a bridge that is
// whether it leads to a network card, whatever its name: a host of virtual machines and a router often have
// their own address on one that does.
func isInner(dir, name string) bool {
	if _, err := os.Stat(filepath.Join(dir, name, "bridge")); err == nil {
		return !hasCard(dir, name, 0)
	}
	return virtual.MatchString(name)
}

// hasCard follows what an interface is made of, such as the ports of a bridge or the cards of a bond.
func hasCard(dir, name string, depth int) bool {
	if _, err := os.Stat(filepath.Join(dir, name, "device")); err == nil {
		return true
	}
	lower, _ := filepath.Glob(filepath.Join(dir, name, "lower_*")) // the pattern is valid
	return depth < 8 && slices.ContainsFunc(lower, func(one string) bool {
		return hasCard(dir, strings.TrimPrefix(filepath.Base(one), "lower_"), depth+1)
	})
}

func ownAddresses() ([]ownAddress, error) {
	all, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []ownAddress
	for _, one := range all {
		if one.Flags&net.FlagUp == 0 {
			continue
		}
		addresses, err := one.Addrs()
		if err != nil {
			return nil, err
		}
		for _, address := range addresses {
			prefix, err := netip.ParsePrefix(address.String())
			if err != nil {
				continue
			}
			if ip := prefix.Addr().Unmap(); ip.IsGlobalUnicast() {
				out = append(out, ownAddress{ip, one.Name, isInner(interfaces, one.Name)})
			}
		}
	}
	return out, nil
}

// usable are the addresses to offer: the one that the user's SSH connection came in at first, then
// those of IPv4. An address that leads only into this machine is offered only when it is that one.
func usable(all []ownAddress, from reach) []ownAddress {
	out := slices.DeleteFunc(slices.Clone(all), func(one ownAddress) bool { return one.isVirtual && !from.cameInAt(one.ip) })
	rank := func(one ownAddress) int {
		switch {
		case from.cameInAt(one.ip):
			return 0
		case one.ip.Is4():
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b ownAddress) int { return cmp.Compare(rank(a), rank(b)) })
	return out
}

func (r reach) cameInAt(ip netip.Addr) bool { return !r.guessed && r.host == ip.String() }

func (a ownAddress) text(from reach) string {
	out := a.ip.String() + " (" + a.inter + ")"
	if from.cameInAt(a.ip) {
		out += ", where your SSH connection came in"
	}
	if !isPrivate(a.ip) {
		out += ", which is not a private address"
	}
	return out
}

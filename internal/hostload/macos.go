package hostload

import "encoding/binary"

// This file has what macOS needs, so that it is tested everywhere.

// parseLoadavg reads the struct loadavg of sys/resource.h: three fixed-point numbers, a gap, and the
// 64-bit scale.
func parseLoadavg(raw []byte) (load [3]float64, ok bool) {
	if len(raw) != 24 {
		return load, false
	}
	scale := binary.LittleEndian.Uint64(raw[16:])
	if scale == 0 {
		return load, false
	}
	for i := range load {
		load[i] = float64(binary.LittleEndian.Uint32(raw[4*i:])) / float64(scale)
	}
	return load, true
}

// usedMemory is what is not available, given the share in percent that is.
func usedMemory(total uint64, available uint32) (used uint64, ok bool) {
	if total == 0 || available > 100 {
		return 0, false
	}
	return total / 100 * uint64(100-available), true
}

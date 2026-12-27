package hostload

import (
	"encoding/binary"
	"testing"
)

func TestLoadavgOfMacOS(t *testing.T) {
	raw := make([]byte, 24)
	for i, n := range []uint32{1024, 2560, 4096} {
		binary.LittleEndian.PutUint32(raw[4*i:], n)
	}
	if _, ok := parseLoadavg(raw); ok {
		t.Error("read without a scale")
	}
	binary.LittleEndian.PutUint64(raw[16:], 2048)
	if got, ok := parseLoadavg(raw); !ok || got != [3]float64{0.5, 1.25, 2} {
		t.Errorf("%v %v", got, ok)
	}
	if _, ok := parseLoadavg(raw[:20]); ok {
		t.Error("read a short answer")
	}
}

func TestMemoryOfMacOS(t *testing.T) {
	if used, ok := usedMemory(16000, 40); !ok || used != 9600 {
		t.Errorf("%d %v", used, ok)
	}
	if _, ok := usedMemory(16000, 101); ok {
		t.Error("more than all is available")
	}
	if _, ok := usedMemory(0, 40); ok {
		t.Error("no memory at all")
	}
}

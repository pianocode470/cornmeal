package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"errors"
	"fmt"
)

// fatAlignLog2 says where each program starts inside a universal file: 2^14
// bytes, the page size on Apple chips, as Apple's own lipo tool uses.
const fatAlignLog2 = 14

// fatMachO joins Mac programs for different processors into one universal
// ("fat") file, like Apple's lipo tool, which only runs on a Mac. The
// layout is a small big-endian header listing each program's processor,
// offset and size, followed by the programs themselves, unchanged. Each
// keeps the ad-hoc signature Go's linker gave it.
func fatMachO(programs [][]byte) ([]byte, error) {
	if len(programs) == 0 {
		return nil, errors.New("no programs to join")
	}
	type arch struct {
		cpu, sub uint32
		data     []byte
	}
	var archs []arch
	for i, p := range programs {
		f, err := macho.NewFile(bytes.NewReader(p))
		if err != nil {
			return nil, fmt.Errorf("program %d is not a Mac program: %w", i, err)
		}
		archs = append(archs, arch{uint32(f.Cpu), f.SubCpu, p})
		f.Close()
	}

	const align = 1 << fatAlignLog2
	headerSize := 8 + 20*len(archs)
	offset := roundUp(headerSize, align)
	var out bytes.Buffer
	be := binary.BigEndian
	write := func(v uint32) { binary.Write(&out, be, v) }
	write(macho.MagicFat)
	write(uint32(len(archs)))
	offsets := make([]int, len(archs))
	for i, a := range archs {
		offsets[i] = offset
		write(a.cpu)
		write(a.sub)
		write(uint32(offset))
		write(uint32(len(a.data)))
		write(fatAlignLog2)
		offset = roundUp(offset+len(a.data), align)
	}
	for i, a := range archs {
		out.Write(make([]byte, offsets[i]-out.Len()))
		out.Write(a.data)
	}
	return out.Bytes(), nil
}

func roundUp(n, align int) int { return (n + align - 1) / align * align }

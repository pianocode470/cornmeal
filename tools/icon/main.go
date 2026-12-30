// Command icon makes every file that shows Cornmeal's icon from the drawings
// in this folder: the browser tab, phone home screens, the Windows program,
// the Mac app and the Unraid template.
//
// The drawings are the .svg files. The .png next to each one is the same
// picture at 1024x1024, saved with a browser, because Go can't draw SVG
// itself. scoop-small is a simpler scoop that stays clear at 32 pixels and
// less; scoop-full and scoop-maskable fill the whole square, for systems that
// cut the corners themselves.
//
// Usage, from the repository root, after changing a drawing and its .png:
//
//	go run ./tools/icon
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

// smallest sizes use the simpler drawing.
const smallUpTo = 32

// macInner is how much of a Mac icon's width the picture fills. Mac icons
// have an empty edge around them, so without it ours would look too big.
const macInner = 824.0 / 1024

func main() {
	if err := run("."); err != nil {
		fmt.Fprintln(os.Stderr, "icon:", err)
		os.Exit(1)
	}
}

// run reads the drawings under root/tools/icon and writes the icons.
func run(root string) error {
	art := map[string]image.Image{}
	for _, name := range []string{"scoop", "scoop-small", "scoop-full", "scoop-maskable"} {
		b, err := os.ReadFile(filepath.Join(root, "tools", "icon", name+".png"))
		if err != nil {
			return err
		}
		if art[name], err = png.Decode(bytes.NewReader(b)); err != nil {
			return fmt.Errorf("%s.png: %w", name, err)
		}
	}
	rounded := func(size int) *image.NRGBA {
		if size <= smallUpTo {
			return shrink(art["scoop-small"], size)
		}
		return shrink(art["scoop"], size)
	}

	files := map[string][]byte{
		"web/static/icons/icon-192.png":     pngBytes(rounded(192)),
		"web/static/icons/icon-512.png":     pngBytes(rounded(512)),
		"web/static/icons/maskable-192.png": pngBytes(shrink(art["scoop-maskable"], 192)),
		"web/static/icons/maskable-512.png": pngBytes(shrink(art["scoop-maskable"], 512)),
		"web/static/icons/apple-touch.png":  pngBytes(shrink(art["scoop-full"], 180)),
		"web/static/favicon.ico":            ico([]*image.NRGBA{rounded(16), rounded(32), rounded(48)}),
		"deploy/unraid/icon.png":            pngBytes(rounded(256)),
		"internal/desktop/cornmeal.icns":    icns(rounded),
	}
	var windows []*image.NRGBA
	for _, size := range []int{16, 20, 24, 32, 40, 48, 64, 256} {
		windows = append(windows, rounded(size))
	}
	// go build puts these into cornmeal.exe by itself, because of their
	// names and because they are next to main.go.
	files["cmd/cornmeal/icon_windows_amd64.syso"] = syso(windows, 0x8664, 3)
	files["cmd/cornmeal/icon_windows_arm64.syso"] = syso(windows, 0xaa64, 2)

	for name, b := range files {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// shrink scales a square picture down. Every new pixel is the average of the
// area it covers, weighted by opacity so clear corners don't darken the edge.
func shrink(src image.Image, size int) *image.NRGBA {
	b := src.Bounds()
	from := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(from, from.Bounds(), src, b.Min, draw.Src)
	scale := float64(b.Dx()) / float64(size)
	// overlap is how much of source pixel i lies between lo and hi.
	overlap := func(i int, lo, hi float64) float64 {
		return math.Min(hi, float64(i+1)) - math.Max(lo, float64(i))
	}
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		y0, y1 := float64(y)*scale, float64(y+1)*scale
		for x := range size {
			x0, x1 := float64(x)*scale, float64(x+1)*scale
			var r, g, bl, a, area float64
			for sy := int(y0); sy < from.Rect.Dy() && float64(sy) < y1; sy++ {
				for sx := int(x0); sx < from.Rect.Dx() && float64(sx) < x1; sx++ {
					w := overlap(sx, x0, x1) * overlap(sy, y0, y1)
					c := from.NRGBAAt(sx, sy)
					wa := w * float64(c.A)
					r += float64(c.R) * wa
					g += float64(c.G) * wa
					bl += float64(c.B) * wa
					a += wa
					area += w
				}
			}
			if a == 0 {
				continue
			}
			round := func(v float64) uint8 { return uint8(math.Round(v)) }
			out.SetNRGBA(x, y, color.NRGBA{round(r / a), round(g / a), round(bl / a), round(a / area)})
		}
	}
	return out
}

func pngBytes(img image.Image) []byte {
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&b, img); err != nil {
		panic(err) // writing to memory
	}
	return b.Bytes()
}

// winImage is one size inside a Windows icon. Large ones are PNG; small ones
// are plain bitmaps, which every part of Windows can read.
func winImage(img *image.NRGBA) []byte {
	size := img.Rect.Dx()
	if size >= 256 {
		return pngBytes(img)
	}
	maskRow := (size + 31) / 32 * 4
	var b bytes.Buffer
	put(&b, uint32(40), int32(size), int32(size*2), uint16(1), uint16(32),
		uint32(0), uint32(size*size*4+maskRow*size), int32(0), int32(0), uint32(0), uint32(0))
	for y := size - 1; y >= 0; y-- { // bitmaps start at the bottom
		for x := range size {
			c := img.NRGBAAt(x, y)
			b.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	// The old black-and-white mask, for anything that ignores opacity.
	for y := size - 1; y >= 0; y-- {
		row := make([]byte, maskRow)
		for x := range size {
			if img.NRGBAAt(x, y).A < 128 {
				row[x/8] |= 0x80 >> (x % 8)
			}
		}
		b.Write(row)
	}
	return b.Bytes()
}

// winEntry describes one size: width, height, colors, reserved, planes, bits
// and length. A width of 0 means 256.
func winEntry(b *bytes.Buffer, img *image.NRGBA, length int) {
	size := uint8(img.Rect.Dx() % 256)
	put(b, size, size, uint8(0), uint8(0), uint16(1), uint16(32), uint32(length))
}

// ico is a Windows .ico file, which browsers also use for tabs.
func ico(images []*image.NRGBA) []byte {
	var head, data bytes.Buffer
	put(&head, uint16(0), uint16(1), uint16(len(images)))
	for _, img := range images {
		d := winImage(img)
		winEntry(&head, img, len(d))
		put(&head, uint32(6+16*len(images)+data.Len()))
		data.Write(d)
	}
	return append(head.Bytes(), data.Bytes()...)
}

// icns is a Mac icon file: a list of PNGs, each with a code for its size.
func icns(rounded func(int) *image.NRGBA) []byte {
	var body bytes.Buffer
	for _, e := range []struct {
		code string
		size int
	}{
		{"ic11", 32}, {"ic12", 64}, {"ic07", 128}, {"ic13", 256}, {"ic08", 256},
		{"ic14", 512}, {"ic09", 512}, {"ic10", 1024},
	} {
		inner := int(math.Round(float64(e.size) * macInner))
		canvas := image.NewNRGBA(image.Rect(0, 0, e.size, e.size))
		at := image.Pt((e.size-inner)/2, (e.size-inner)/2)
		draw.Draw(canvas, image.Rectangle{Min: at, Max: at.Add(image.Pt(inner, inner))}, rounded(inner), image.Point{}, draw.Src)
		b := pngBytes(canvas)
		body.WriteString(e.code)
		binary.Write(&body, binary.BigEndian, uint32(8+len(b)))
		body.Write(b)
	}
	out := []byte("icns")
	out = binary.BigEndian.AppendUint32(out, uint32(8+body.Len()))
	return append(out, body.Bytes()...)
}

// Resource types and the language of the icon in a Windows program.
const (
	rtIcon      = 3
	rtGroupIcon = 14
	langEnglish = 0x409
)

// syso is an object file holding the icon as a Windows resource. It has one
// section, .rsrc: a tree of type, number and language, then the data. The
// linker fills in where each piece of data ends up, using the relocations
// at the end (their type differs per processor).
func syso(images []*image.NRGBA, machine, relocType uint16) []byte {
	type resource struct {
		kind, id uint32
		data     []byte
	}
	var group bytes.Buffer
	put(&group, uint16(0), uint16(1), uint16(len(images)))
	var all []resource
	for i, img := range images {
		d := winImage(img)
		winEntry(&group, img, len(d))
		put(&group, uint16(i+1))
		all = append(all, resource{rtIcon, uint32(i + 1), d})
	}
	all = append(all, resource{rtGroupIcon, 1, group.Bytes()})

	// Sizes of the pieces of the tree, to know where each one starts.
	const dir, entry, leaf, sub = 16, 8, 16, 0x80000000
	n := len(all)
	iconDir := dir + 2*entry
	groupDir := iconDir + dir + len(images)*entry
	langDirs := groupDir + dir + entry
	leaves := langDirs + n*(dir+entry)
	dataAt := leaves + n*leaf

	var tree, data bytes.Buffer
	header := func(entries int) { put(&tree, uint32(0), uint32(0), uint32(0), uint16(0), uint16(entries)) }
	header(2)
	put(&tree, uint32(rtIcon), uint32(sub|iconDir), uint32(rtGroupIcon), uint32(sub|groupDir))
	for i, r := range all {
		if i == 0 {
			header(len(images))
		} else if r.kind == rtGroupIcon {
			header(1)
		}
		put(&tree, r.id, uint32(sub|(langDirs+i*(dir+entry))))
	}
	for i := range all {
		header(1)
		put(&tree, uint32(langEnglish), uint32(leaves+i*leaf))
	}
	for _, r := range all {
		put(&tree, uint32(dataAt+data.Len()), uint32(len(r.data)), uint32(0), uint32(0))
		data.Write(r.data)
		data.Write(make([]byte, (8-data.Len()%8)%8))
	}
	section := append(tree.Bytes(), data.Bytes()...)

	const fileHeader, sectionHeader = 20, 40
	start := fileHeader + sectionHeader
	relocs := start + len(section)
	symbols := relocs + n*10
	var b bytes.Buffer
	put(&b, machine, uint16(1), uint32(0), uint32(symbols), uint32(1), uint16(0), uint16(0))
	b.WriteString(".rsrc\x00\x00\x00")
	put(&b, uint32(0), uint32(0), uint32(len(section)), uint32(start), uint32(relocs), uint32(0),
		uint16(n), uint16(0), uint32(0x40000040)) // readable, initialized data
	b.Write(section)
	for i := range all {
		put(&b, uint32(leaves+i*leaf), uint32(0), relocType)
	}
	b.WriteString(".rsrc\x00\x00\x00")
	put(&b, uint32(0), int16(1), uint16(0), uint8(3), uint8(0)) // a static symbol in section 1
	put(&b, uint32(4))                                          // an empty string table
	return b.Bytes()
}

// put writes values the way Windows files store them, smallest byte first.
func put(b *bytes.Buffer, values ...any) {
	for _, v := range values {
		if err := binary.Write(b, binary.LittleEndian, v); err != nil {
			panic(err) // writing to memory
		}
	}
}

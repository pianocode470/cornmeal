package pdftext

import (
	"bytes"
	"cmp"
	"compress/zlib"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/ledongthuc/pdf"
)

// This file finds the photos in a PDF. The PDF library can't unpack JPEGs,
// which is how nearly all photos are stored, so the picture data is read here.

// Limits on what counts as a photo worth offering, and on hostile files.
const (
	minPhotoPixels = 200        // smaller is a logo, an icon or a thumbnail
	minPhotoPoints = 90         // an inch and a quarter on paper
	maxPhotoAspect = 3.0        // longer is a banner or a divider
	maxPhotoSize   = 40_000_000 // pixels unpacked at once
	maxPhotos      = 24
	maxPhotoPages  = 50
)

var errPhoto = errors.New("the photo can't be read")

// Photo is one photo in a PDF and where it is on the page.
type Photo struct {
	Page           int // from 0
	PixelsW        int
	PixelsH        int
	x0, y0, x1, y1 float64 // on the page, in points; y grows upward
	key            string  // which picture it is, when one is drawn twice
	image          pdf.Value
	data           []byte
}

func (p Photo) area() float64 { return (p.x1 - p.x0) * (p.y1 - p.y0) }

// Photos is every photo in a PDF, in reading order, and which one is most
// likely the finished dish.
type Photos struct {
	List []Photo
	Best int // an index in List, or -1 when there is no clear winner
}

// FindPhotos looks through a PDF for photos. Small pictures, banners, scans of
// whole pages and pictures repeated on every page are left out.
func FindPhotos(data []byte) (out Photos, err error) {
	out.Best = -1
	defer func() {
		if r := recover(); r != nil {
			out, err = Photos{Best: -1}, ErrUnreadable
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return out, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}

	var found []Photo
	onPages := map[string]map[int]bool{}
	var titleY float64
	hasTitle := false
	pageW, pageH := 0.0, 0.0
	for i := 0; i < min(r.NumPage(), maxPhotoPages); i++ {
		p := r.Page(i + 1)
		if p.V.IsNull() {
			continue
		}
		w, h := pageSize(p)
		walk := &walker{onImage: func(v pdf.Value, at matrix) {
			if len(found) >= 1000 {
				panic(errTooComplex)
			}
			ph, ok := placed(v, at)
			if !ok {
				return
			}
			ph.Page, ph.data = i, data
			if onPages[ph.key] == nil {
				onPages[ph.key] = map[int]bool{}
			}
			onPages[ph.key][i] = true
			if ph.area() > 0.8*w*h {
				return // a scanned page or a background
			}
			found = append(found, ph)
		}}
		if contents := p.V.Key("Contents"); !contents.IsNull() {
			walk.walk(contents, p.Resources(), graphics{ctm: identity, scale: 1}, 0)
		}
		if i == 0 {
			pageW, pageH = w, h
			rows, _ := dropPrintEdges(rowsOf(walk.texts))
			var title string
			title, titleY = headline(rows)
			hasTitle = title != ""
		}
	}

	// Keep each picture once, where it is drawn largest.
	largest := map[string]int{}
	for i, p := range found {
		if j, ok := largest[p.key]; !ok || p.area() > found[j].area() {
			largest[p.key] = i
		}
	}
	for i, p := range found {
		if largest[p.key] == i && len(onPages[p.key]) < 3 {
			out.List = append(out.List, p)
		}
	}
	slices.SortStableFunc(out.List, func(a, b Photo) int {
		return cmp.Or(cmp.Compare(a.Page, b.Page), cmp.Compare(b.y1, a.y1), cmp.Compare(a.x0, b.x0))
	})
	out.List = out.List[:min(len(out.List), maxPhotos)]
	out.Best = best(out.List, pageW, pageH, titleY, hasTitle)
	return out, nil
}

// best picks the photo of the finished dish: the one large photo on the first
// page, or on the second when the first has none. When two are about as large,
// the one right by the title wins. A first page with no large photo but just
// one smaller one, such as the thumbnail by the title on a recipe card, gives
// that one. Otherwise nothing does: a wrong photo is worse than none.
func best(list []Photo, pageW, pageH, titleY float64, hasTitle bool) int {
	for page := range 2 {
		var big, all []int
		for i, p := range list {
			if p.Page != page {
				continue
			}
			all = append(all, i)
			if p.x1-p.x0 >= 0.25*pageW {
				big = append(big, i)
			}
		}
		if len(big) == 0 {
			// Everything in list already passed the size checks for logos
			// and icons in placed, so a lone photo here is the dish.
			if page == 0 && len(all) == 1 {
				return all[0]
			}
			continue
		}
		slices.SortStableFunc(big, func(a, b int) int { return cmp.Compare(list[b].area(), list[a].area()) })
		if len(big) == 1 || list[big[0]].area() >= 1.5*list[big[1]].area() {
			return big[0]
		}
		if page > 0 || !hasTitle {
			return -1
		}
		gap := func(i int) float64 {
			return max(list[i].y0-titleY, titleY-list[i].y1, 0)
		}
		slices.SortStableFunc(big, func(a, b int) int { return cmp.Compare(gap(a), gap(b)) })
		if near, next := gap(big[0]), gap(big[1]); near < 0.2*pageH && next-near > 0.15*pageH {
			return big[0]
		}
		return -1
	}
	return -1
}

func pageSize(p pdf.Page) (w, h float64) {
	for v, depth := p.V, 0; !v.IsNull() && depth < 32; v, depth = v.Key("Parent"), depth+1 {
		if b := v.Key("MediaBox"); b.Len() == 4 {
			return math.Abs(b.Index(2).Float64() - b.Index(0).Float64()), math.Abs(b.Index(3).Float64() - b.Index(1).Float64())
		}
	}
	return 612, 792 // US Letter
}

// placed reports a picture that is large enough to be a photo and stored in a
// way Decode can read.
func placed(v pdf.Value, at matrix) (Photo, bool) {
	p := Photo{image: v, PixelsW: int(v.Key("Width").Int64()), PixelsH: int(v.Key("Height").Int64())}
	if p.PixelsW < minPhotoPixels || p.PixelsH < minPhotoPixels || p.PixelsW > maxPhotoSize/p.PixelsH || v.Key("ImageMask").Bool() {
		return Photo{}, false
	}
	var b box
	for _, c := range [4][2]float64{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
		b.add(at, c[0], c[1])
	}
	p.x0, p.y0, p.x1, p.y1 = b.x0, b.y0, b.x1, b.y1
	w, h := p.x1-p.x0, p.y1-p.y0
	if !(w >= minPhotoPoints && h >= minPhotoPoints && w <= maxPhotoAspect*h && h <= maxPhotoAspect*w) {
		return Photo{}, false
	}
	filters := filterNames(v)
	for i, f := range filters {
		if f != "FlateDecode" && (f != "DCTDecode" || i != len(filters)-1) {
			return Photo{}, false
		}
	}
	if !slices.Contains(filters, "DCTDecode") {
		if _, err := colorsOf(v); err != nil {
			return Photo{}, false
		}
	}
	offset, ok := streamOffset(v)
	if !ok {
		return Photo{}, false
	}
	p.key = strconv.FormatInt(offset, 10)
	return p, true
}

func filterNames(v pdf.Value) []string {
	f := v.Key("Filter")
	switch f.Kind() {
	case pdf.Name:
		return []string{f.Name()}
	case pdf.Array:
		var out []string
		for i := range min(f.Len(), 8) {
			out = append(out, f.Index(i).Name())
		}
		return out
	}
	return nil
}

// streamOffset says where in the file a picture's data starts. The library
// gives this only as the end of the value's description, "<<...>>@1234".
func streamOffset(v pdf.Value) (int64, bool) {
	if v.Kind() != pdf.Stream {
		return 0, false
	}
	s := v.String()
	n, err := strconv.ParseInt(s[strings.LastIndexByte(s, '@')+1:], 10, 64)
	return n, err == nil && n > 0
}

// Decode unpacks the photo. The data comes from an untrusted file, so a panic
// on the way is an error like any other.
func (p Photo) Decode() (img image.Image, err error) {
	defer func() {
		if r := recover(); r != nil {
			img, err = nil, errPhoto
		}
	}()
	return decodeImage(p.data, p.image, true)
}

func decodeImage(file []byte, v pdf.Value, withMask bool) (image.Image, error) {
	offset, ok := streamOffset(v)
	length := v.Key("Length").Int64()
	if !ok || length <= 0 || offset > int64(len(file)) || length > int64(len(file))-offset {
		return nil, errPhoto
	}
	raw := file[offset : offset+length]
	w, h := int(v.Key("Width").Int64()), int(v.Key("Height").Int64())
	if w <= 0 || h <= 0 || w > maxPhotoSize/h {
		return nil, errPhoto
	}

	filters := filterNames(v)
	for i, f := range filters {
		params := v.Key("DecodeParms")
		if params.Kind() == pdf.Array {
			params = params.Index(i)
		}
		switch f {
		case "FlateDecode":
			var err error
			if raw, err = inflate(raw, params); err != nil {
				return nil, err
			}
		case "DCTDecode":
			// The size inside the JPEG is the one that counts.
			c, err := jpeg.DecodeConfig(bytes.NewReader(raw))
			if err != nil || c.Width <= 0 || c.Height <= 0 || c.Width > maxPhotoSize/c.Height {
				return nil, errPhoto
			}
			return jpeg.Decode(bytes.NewReader(raw))
		default:
			return nil, errPhoto
		}
	}

	colors, err := colorsOf(v)
	if err != nil {
		return nil, err
	}
	n := colors.channels
	if len(raw) < w*h*n {
		return nil, errPhoto
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		c := raw[i*n : i*n+n]
		var r, g, b byte
		switch {
		case colors.palette != nil:
			at := int(c[0]) * 3
			if at+3 > len(colors.palette) {
				continue
			}
			r, g, b = colors.palette[at], colors.palette[at+1], colors.palette[at+2]
		case n == 1:
			r, g, b = c[0], c[0], c[0]
		case n == 3:
			r, g, b = c[0], c[1], c[2]
		default:
			r, g, b = color.CMYKToRGB(c[0], c[1], c[2], c[3])
		}
		out.Pix[i*4], out.Pix[i*4+1], out.Pix[i*4+2], out.Pix[i*4+3] = r, g, b, 255
	}
	if mask := v.Key("SMask"); withMask && mask.Kind() == pdf.Stream {
		m, err := decodeImage(file, mask, false)
		if err == nil && m.Bounds() == out.Bounds() {
			overWhite(out, m)
		}
	}
	return out, nil
}

// overWhite puts a see-through picture on white, as on paper.
func overWhite(img *image.RGBA, mask image.Image) {
	b := img.Bounds()
	for y := range b.Dy() {
		for x := range b.Dx() {
			a := int(color.GrayModel.Convert(mask.At(x, y)).(color.Gray).Y)
			if a == 255 {
				continue
			}
			px := img.Pix[img.PixOffset(x, y):]
			for c := range 3 {
				px[c] = byte((int(px[c])*a + 255*(255-a)) / 255)
			}
		}
	}
}

// colors says how a picture without JPEG packing stores its colors.
type colors struct {
	channels int
	palette  []byte // three bytes for each color, when pixels are numbers
}

func colorsOf(v pdf.Value) (colors, error) {
	if v.Key("BitsPerComponent").Int64() != 8 || !v.Key("Decode").IsNull() {
		return colors{}, errPhoto
	}
	cs := v.Key("ColorSpace")
	if cs.Kind() == pdf.Array && cs.Index(0).Name() == "Indexed" {
		table := cs.Index(3)
		if channelsOf(cs.Index(1)) != 3 || table.Kind() != pdf.String {
			return colors{}, errPhoto
		}
		return colors{channels: 1, palette: []byte(table.RawString())}, nil
	}
	n := channelsOf(cs)
	if n == 0 {
		return colors{}, errPhoto
	}
	return colors{channels: n}, nil
}

func channelsOf(cs pdf.Value) int {
	name := cs.Name()
	if cs.Kind() == pdf.Array {
		name = cs.Index(0).Name()
	}
	switch name {
	case "DeviceRGB", "CalRGB":
		return 3
	case "DeviceGray", "CalGray":
		return 1
	case "DeviceCMYK":
		return 4
	case "ICCBased":
		if n := int(cs.Index(1).Key("N").Int64()); n == 1 || n == 3 || n == 4 {
			return n
		}
	}
	return 0
}

// inflate unpacks zlib data and undoes the row filters PNG uses.
func inflate(data []byte, params pdf.Value) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, errPhoto
	}
	defer zr.Close()
	const limit = 4 * maxPhotoSize
	out, err := io.ReadAll(io.LimitReader(zr, limit+1))
	if len(out) > limit || (err != nil && len(out) == 0) {
		return nil, errPhoto
	}
	predictor := params.Key("Predictor").Int64()
	if predictor <= 1 {
		return out, nil
	}
	if predictor < 10 {
		return nil, errPhoto
	}
	channels := max(1, params.Key("Colors").Int64())
	columns := max(1, params.Key("Columns").Int64())
	if bits := params.Key("BitsPerComponent"); channels > 4 || columns > maxPhotoSize || (!bits.IsNull() && bits.Int64() != 8) {
		return nil, errPhoto
	}
	return undoPNG(out, int(channels), int(columns*channels))
}

// undoPNG removes PNG row filters: each row starts with a byte that says how
// its bytes were predicted from the ones to the left and above.
func undoPNG(data []byte, step, width int) ([]byte, error) {
	out := make([]byte, 0, len(data))
	above := make([]byte, width)
	for len(data) > width {
		kind, row := data[0], data[1:width+1]
		data = data[width+1:]
		for i := range row {
			var left, corner byte
			if i >= step {
				left, corner = row[i-step], above[i-step]
			}
			switch kind {
			case 0:
			case 1:
				row[i] += left
			case 2:
				row[i] += above[i]
			case 3:
				row[i] += byte((int(left) + int(above[i])) / 2)
			case 4:
				row[i] += paeth(left, above[i], corner)
			default:
				return nil, errPhoto
			}
		}
		out = append(out, row...)
		above = row
	}
	return out, nil
}

func paeth(a, b, c byte) byte {
	p := int(a) + int(b) - int(c)
	pa, pb, pc := absInt(p-int(a)), absInt(p-int(b)), absInt(p-int(c))
	switch {
	case pa <= pb && pa <= pc:
		return a
	case pb <= pc:
		return b
	}
	return c
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

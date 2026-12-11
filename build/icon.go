//go:build ignore

// 从 build/icon.png（由 build/icon.svg 栅格化）生成 build/icon.ico 与 Windows 资源对象文件（.syso）。
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

var icoSizes = []int{16, 32, 48, 64, 128, 256}

// areaResize 使用预乘 Alpha 面积加权平均缩小图像，避免透明边缘黑边。
func areaResize(src image.Image, dstSize int) *image.NRGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, dstSize, dstSize))
	sxScale := float64(sw) / float64(dstSize)
	syScale := float64(sh) / float64(dstSize)

	for dy := 0; dy < dstSize; dy++ {
		y0 := float64(dy) * syScale
		y1 := float64(dy+1) * syScale
		iy0 := int(math.Floor(y0))
		iy1 := int(math.Ceil(y1))
		if iy1 > sh {
			iy1 = sh
		}
		for dx := 0; dx < dstSize; dx++ {
			x0 := float64(dx) * sxScale
			x1 := float64(dx+1) * sxScale
			ix0 := int(math.Floor(x0))
			ix1 := int(math.Ceil(x1))
			if ix1 > sw {
				ix1 = sw
			}
			var rSum, gSum, bSum, aSum, area float64
			for sy := iy0; sy < iy1; sy++ {
				wy := math.Min(float64(sy+1), y1) - math.Max(float64(sy), y0)
				if wy <= 0 {
					continue
				}
				for sx := ix0; sx < ix1; sx++ {
					wx := math.Min(float64(sx+1), x1) - math.Max(float64(sx), x0)
					if wx <= 0 {
						continue
					}
					w := wx * wy
					r16, g16, b16, a16 := src.At(sb.Min.X+sx, sb.Min.Y+sy).RGBA()
					rSum += float64(r16) * w
					gSum += float64(g16) * w
					bSum += float64(b16) * w
					aSum += float64(a16) * w
					area += w
				}
			}
			if area <= 0 || aSum <= 0 {
				continue
			}
			aNorm := aSum / area / 65535.0
			r := clampU8((rSum / aSum) * 255.0)
			g := clampU8((gSum / aSum) * 255.0)
			b := clampU8((bSum / aSum) * 255.0)
			a := clampU8(aNorm * 255.0)
			dst.SetNRGBA(dx, dy, color.NRGBA{R: r, G: g, B: b, A: a})
		}
	}
	return dst
}

func clampU8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func encodePNG(im image.Image) []byte {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, im); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

type iconFrame struct {
	size int
	data []byte
}

func buildICO(frames []iconFrame) []byte {
	le := binary.LittleEndian
	ico := make([]byte, 6+len(frames)*16)
	le.PutUint16(ico[2:], 1)
	le.PutUint16(ico[4:], uint16(len(frames)))
	for i, f := range frames {
		entry := ico[6+i*16:]
		dim := byte(f.size) // 256 encodes as 0 per ICO spec
		entry[0], entry[1] = dim, dim
		le.PutUint16(entry[4:], 1)
		le.PutUint16(entry[6:], 32)
		le.PutUint32(entry[8:], uint32(len(f.data)))
		le.PutUint32(entry[12:], uint32(len(ico)))
		ico = append(ico, f.data...)
	}
	return ico
}

func buildGroupIcon(frames []iconFrame) []byte {
	le := binary.LittleEndian
	out := make([]byte, 6+len(frames)*14)
	le.PutUint16(out[2:], 1)
	le.PutUint16(out[4:], uint16(len(frames)))
	for i, f := range frames {
		entry := out[6+i*14:]
		dim := byte(f.size)
		entry[0], entry[1] = dim, dim
		le.PutUint16(entry[4:], 1)
		le.PutUint16(entry[6:], 32)
		le.PutUint32(entry[8:], uint32(len(f.data)))
		le.PutUint16(entry[12:], uint16(i+1))
	}
	return out
}

type rsrcLeaf struct {
	typeID uint32
	resID  uint32
	data   []byte
}

// buildCOFF 生成仅包含 .rsrc 节的 Windows COFF 资源对象（供 go build 自动链接）。
func buildCOFF(machine uint16, relocType uint16, frames []iconFrame, manifest []byte) []byte {
	le := binary.LittleEndian
	group := buildGroupIcon(frames)

	type groupSpec struct {
		typeID uint32
		items  []rsrcLeaf
	}
	var iconItems []rsrcLeaf
	for i, f := range frames {
		iconItems = append(iconItems, rsrcLeaf{typeID: 3, resID: uint32(i + 1), data: f.data})
	}
	groups := []groupSpec{
		{typeID: 3, items: iconItems},
		{typeID: 14, items: []rsrcLeaf{{typeID: 14, resID: 1, data: group}}},
		{typeID: 24, items: []rsrcLeaf{{typeID: 24, resID: 1, data: manifest}}},
	}

	// 计算目录与数据条目布局（全部按 8 字节对齐）。
	// 1. Root dir (16 + 3*8 = 40)
	// 2. Type dirs + Lang dirs
	// 3. Data entries (16 bytes each)
	// 4. Raw payloads (8-byte aligned)
	totalItems := 0
	for _, g := range groups {
		totalItems += len(g.items)
	}

	dirSize := func(n int) int { return 16 + n*8 }
	cursor := dirSize(len(groups))
	typeDirOff := make([]int, len(groups))
	langDirOff := make([][]int, len(groups))
	for gi, g := range groups {
		typeDirOff[gi] = cursor
		cursor += dirSize(len(g.items))
		langDirOff[gi] = make([]int, len(g.items))
		for ii := range g.items {
			langDirOff[gi][ii] = cursor
			cursor += dirSize(1)
		}
	}
	dataEntryBase := cursor
	cursor += totalItems * 16
	align8 := func(n int) int { return (n + 7) &^ 7 }
	cursor = align8(cursor)

	payloadOff := make([]int, 0, totalItems)
	for _, g := range groups {
		for _, item := range g.items {
			payloadOff = append(payloadOff, cursor)
			cursor = align8(cursor + len(item.data))
		}
	}

	rsrc := make([]byte, cursor)
	writeDir := func(off int, entries [][2]uint32) {
		le.PutUint16(rsrc[off+14:], uint16(len(entries)))
		for i, e := range entries {
			le.PutUint32(rsrc[off+16+i*8:], e[0])
			le.PutUint32(rsrc[off+16+i*8+4:], e[1])
		}
	}

	const subDirBit = uint32(0x80000000)
	rootEntries := make([][2]uint32, len(groups))
	for gi, g := range groups {
		rootEntries[gi] = [2]uint32{g.typeID, subDirBit | uint32(typeDirOff[gi])}
	}
	writeDir(0, rootEntries)

	relocs := make([]uint32, 0, totalItems)
	idx := 0
	for gi, g := range groups {
		tEntries := make([][2]uint32, len(g.items))
		for ii, item := range g.items {
			tEntries[ii] = [2]uint32{item.resID, subDirBit | uint32(langDirOff[gi][ii])}
			deOff := dataEntryBase + idx*16
			writeDir(langDirOff[gi][ii], [][2]uint32{{1033, uint32(deOff)}})
			le.PutUint32(rsrc[deOff:], uint32(payloadOff[idx]))
			le.PutUint32(rsrc[deOff+4:], uint32(len(item.data)))
			copy(rsrc[payloadOff[idx]:], item.data)
			relocs = append(relocs, uint32(deOff))
			idx++
		}
		writeDir(typeDirOff[gi], tEntries)
	}

	const headerSize = 20 + 40
	relocOff := headerSize + len(rsrc)
	symOff := relocOff + len(relocs)*10
	out := make([]byte, symOff+18+4)

	// COFF file header
	le.PutUint16(out[0:], machine)
	le.PutUint16(out[2:], 1)
	le.PutUint32(out[8:], uint32(symOff))
	le.PutUint32(out[12:], 1)
	le.PutUint16(out[18:], 0x0104)

	// .rsrc section header
	copy(out[20:28], ".rsrc")
	le.PutUint32(out[36:], uint32(len(rsrc)))
	le.PutUint32(out[40:], headerSize)
	le.PutUint32(out[44:], uint32(relocOff))
	le.PutUint16(out[52:], uint16(len(relocs)))
	le.PutUint32(out[56:], 0x40000040)

	// .rsrc data
	copy(out[headerSize:], rsrc)

	// Relocations
	for i, va := range relocs {
		base := relocOff + i*10
		le.PutUint32(out[base:], va)
		le.PutUint32(out[base+4:], 0)
		le.PutUint16(out[base+8:], relocType)
	}

	// Symbol table (.rsrc static section symbol) + empty string table
	copy(out[symOff:symOff+8], ".rsrc")
	le.PutUint16(out[symOff+12:], 1)
	out[symOff+16] = 3
	le.PutUint32(out[symOff+18:], 4)
	return out
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: go run build/icon.go <build-dir> [cmd-dir]")
		os.Exit(2)
	}
	root := os.Args[1]
	pngPath := filepath.Join(root, "icon.png")
	f, err := os.Open(pngPath)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		panic(err)
	}

	frames := make([]iconFrame, 0, len(icoSizes))
	for _, n := range icoSizes {
		frames = append(frames, iconFrame{size: n, data: encodePNG(areaResize(src, n))})
	}
	if err := os.WriteFile(filepath.Join(root, "icon.ico"), buildICO(frames), 0644); err != nil {
		panic(err)
	}

	if len(os.Args) >= 3 {
		manifest, err := os.ReadFile(filepath.Join(root, "vitropaste.manifest"))
		if err != nil {
			panic(err)
		}
		cmdDir := os.Args[2]
		targets := []struct {
			arch      string
			machine   uint16
			relocType uint16
		}{
			{"amd64", 0x8664, 0x0003},
			{"arm64", 0xaa64, 0x0002},
		}
		for _, t := range targets {
			syso := buildCOFF(t.machine, t.relocType, frames, manifest)
			outPath := filepath.Join(cmdDir, "rsrc_windows_"+t.arch+".syso")
			if err := os.WriteFile(outPath, syso, 0644); err != nil {
				panic(err)
			}
		}
	}
}

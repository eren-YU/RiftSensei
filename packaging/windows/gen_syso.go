//go:build ignore

// Pure Go stdlib Windows icon & PE/COFF .syso resource generator for RiftSensei.
// Renders a Linear-obsidian + subtle gold geometric RS monogram icon (256/48/32/16 PNG-in-ICO),
// embeds a PerMonitorV2 DPI-aware Windows manifest XML, and writes an AMD64 COFF .syso file
// containing RT_ICON, RT_GROUP_ICON, and RT_MANIFEST resources with valid ADDR32NB relocations.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

const (
	rtIcon      uint32 = 3
	rtGroupIcon uint32 = 14
	rtManifest  uint32 = 24
	langEnUS    uint32 = 0x0409

	imageFileMachineAMD64 uint16 = 0x8664
	imageScnCntInitData   uint32 = 0x00000040
	imageScnMemRead       uint32 = 0x40000000
	imageRelAMD64Addr32NB uint16 = 0x0003
	imageSymClassStatic   uint8  = 3
)

const windowsManifestXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0" xmlns:asmv3="urn:schemas-microsoft-com:asm.v3">
  <assemblyIdentity version="1.0.0.0" processorArchitecture="amd64" name="RiftSensei.Studio" type="win32"/>
  <description>RiftSensei</description>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
  <asmv3:application>
    <asmv3:windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>
      <longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>
    </asmv3:windowsSettings>
  </asmv3:application>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
      <supportedOS Id="{1f676c76-80e1-4239-95bb-83d0f6d0da78}"/>
      <supportedOS Id="{4a2f28e3-53b9-4441-ba9c-d69d4a4a6e38}"/>
      <supportedOS Id="{35138b9a-5d96-4fbd-8e2d-a2440225f93a}"/>
    </application>
  </compatibility>
</assembly>
`

type iconFrame struct {
	size int
	png  []byte
}

func main() {
	icoPath := flag.String("ico", "packaging/windows/riftsensei.ico", "output path for multi-resolution .ico file")
	outPath := flag.String("out", "cmd/riftsensei/rsrc_windows_amd64.syso", "output path for AMD64 COFF .syso resource file")
	flag.Parse()

	sizes := []int{256, 48, 32, 16}
	frames := make([]iconFrame, 0, len(sizes))
	for _, sz := range sizes {
		img := renderIcon(sz)
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		if err := enc.Encode(&buf, img); err != nil {
			fatalf("encode %dx%d png: %v", sz, sz, err)
		}
		frames = append(frames, iconFrame{size: sz, png: buf.Bytes()})
	}

	if *icoPath != "" {
		if err := writeICO(*icoPath, frames); err != nil {
			fatalf("write ico: %v", err)
		}
	}
	if *outPath != "" {
		sysoBytes := buildSyso(frames, []byte(windowsManifestXML))
		if err := writeFileAtomic(*outPath, sysoBytes); err != nil {
			fatalf("write syso: %v", err)
		}
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "gen_syso: "+format+"\n", args...)
	os.Exit(1)
}

func writeFileAtomic(path string, data []byte) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, data, 0o644)
}

// SDF primitives in normalized [-1, 1] canvas space (+y down).
func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func mix(a, b, t float64) float64 {
	return a + (b-a)*t
}

func smoothstep(edge0, edge1, x float64) float64 {
	t := clamp01((x - edge0) / (edge1 - edge0))
	return t * t * (3 - 2*t)
}

func sdRoundedBox(px, py, bx, by, r float64) float64 {
	qx := math.Abs(px) - bx + r
	qy := math.Abs(py) - by + r
	ox := math.Max(qx, 0)
	oy := math.Max(qy, 0)
	return math.Hypot(ox, oy) + math.Min(math.Max(qx, qy), 0) - r
}

func sdSegment(px, py, ax, ay, bx, by float64) float64 {
	pax, pay := px-ax, py-ay
	bax, bay := bx-ax, by-ay
	denom := bax*bax + bay*bay
	h := 0.0
	if denom > 0 {
		h = clamp01((pax*bax + pay*bay) / denom)
	}
	return math.Hypot(pax-bax*h, pay-bay*h)
}

// sdArc computes exact distance to a circular arc centered at (cx, cy) with radius r.
// The arc is symmetric around midAngle with half-span halfAperture in [0, pi].
func sdArc(px, py, cx, cy, r, midAngle, halfAperture float64) float64 {
	dx, dy := px-cx, py-cy
	cosM, sinM := math.Cos(-midAngle), math.Sin(-midAngle)
	lx := dx*cosM - dy*sinM
	ly := math.Abs(dx*sinM + dy*cosM)

	if math.Atan2(ly, lx) <= halfAperture {
		return math.Abs(math.Hypot(lx, ly) - r)
	}
	return math.Hypot(lx-r*math.Cos(halfAperture), ly-r*math.Sin(halfAperture))
}

// sdMonogramRS returns the signed distance to the geometric RS monogram (negative inside stroke).
func sdMonogramRS(x, y float64, strokeHalf float64) float64 {
	// Left letter: geometric R
	// Stem (-0.51, -0.37) -> (-0.51, +0.37)
	d := sdSegment(x, y, -0.51, -0.37, -0.51, 0.37)
	// Top bar & mid bar
	d = math.Min(d, sdSegment(x, y, -0.51, -0.37, -0.28, -0.37))
	d = math.Min(d, sdSegment(x, y, -0.51, 0.00, -0.28, 0.00))
	// Right semicircle bowl of R centered at (-0.28, -0.185), radius 0.185
	d = math.Min(d, sdArc(x, y, -0.28, -0.185, 0.185, 0.0, math.Pi/2.0))
	// Diagonal leg of R
	d = math.Min(d, sdSegment(x, y, -0.29, 0.01, -0.08, 0.37))

	// Right letter: geometric S (balanced horizontal symmetry around x = 0.33)
	// Upper arc spans from -0.52 rad CCW through top (-pi/2) & left (-pi) to +pi/2 (center join).
	// Lower arc spans from -pi/2 (center join) CW through right (0) & bottom (+pi/2) to pi-0.52 rad.
	const (
		upperStart = -0.52
		upperEnd   = -1.5 * math.Pi
		upperMid   = (upperStart + upperEnd) / 2.0
		upperHalf  = (upperStart - upperEnd) / 2.0

		lowerStart = -0.5 * math.Pi
		lowerEnd   = math.Pi - 0.52
		lowerMid   = (lowerStart + lowerEnd) / 2.0
		lowerHalf  = (lowerEnd - lowerStart) / 2.0
	)
	d = math.Min(d, sdArc(x, y, 0.33, -0.185, 0.185, upperMid, upperHalf))
	d = math.Min(d, sdArc(x, y, 0.33, 0.185, 0.185, lowerMid, lowerHalf))

	return d - strokeHalf
}

type rgb struct{ r, g, b float64 }

func mixRGB(a, b rgb, t float64) rgb {
	return rgb{mix(a.r, b.r, t), mix(a.g, b.g, t), mix(a.b, b.b, t)}
}

func renderIcon(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	// 4x4 supersampling produces crisp anti-aliased silhouettes even at 16x16.
	samples := 4
	if size >= 128 {
		samples = 3
	}
	invSamples := 1.0 / float64(samples)
	invTotal := 1.0 / float64(samples*samples)

	// Subtle optical weight increase at tiny icon sizes (16/32) so RS stays bold and legible.
	strokeHalf := 0.068 + 0.015*(16.0/float64(size))
	if size >= 48 {
		strokeHalf = 0.068
	}
	aaWidth := 2.0 / float64(size)

	// Palette: Linear-obsidian + subtle championship gold.
	obsidianTop := rgb{0.082, 0.082, 0.098} // #151519
	obsidianBot := rgb{0.031, 0.031, 0.039} // #08080A
	borderLight := rgb{0.39, 0.33, 0.22}    // muted antique gold edge top-left
	borderDark := rgb{0.14, 0.14, 0.16}     // graphite edge bottom-right
	goldTop := rgb{0.95, 0.85, 0.59}        // #F2D996 champagne highlight
	goldMid := rgb{0.78, 0.61, 0.24}        // #C89B3C Riot gold
	goldBot := rgb{0.58, 0.43, 0.15}        // #946E26 grounded bronze

	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var accR, accG, accB, accA float64

			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					fx := (float64(px)+(float64(sx)+0.5)*invSamples)/float64(size)*2.0 - 1.0
					fy := (float64(py)+(float64(sy)+0.5)*invSamples)/float64(size)*2.0 - 1.0

					cardDist := sdRoundedBox(fx, fy, 0.90, 0.90, 0.36)
					cardAlpha := 1.0 - smoothstep(-aaWidth*0.6, aaWidth*0.6, cardDist)
					if cardAlpha <= 0.001 {
						continue
					}

					// Obsidian vertical gradient + subtle top-left Linear spotlight.
					vGrad := clamp01((fy + 0.90) / 1.80)
					base := mixRGB(obsidianTop, obsidianBot, vGrad)
					spotDist := math.Hypot(fx+0.36, fy+0.52)
					spot := math.Exp(-spotDist * spotDist * 1.65)
					base.r += spot * 0.048
					base.g += spot * 0.044
					base.b += spot * 0.036

					// Very faint diagonal architectural rift line (muted, strictly below monogram).
					if size >= 32 {
						riftDist := sdSegment(fx, fy, -0.78, 0.72, 0.78, -0.72)
						riftLine := (1.0 - smoothstep(0.0, 0.012, riftDist)) * 0.075
						base = mixRGB(base, goldMid, riftLine)
					}

					// Hairline metallic inner bezel.
					bezelWidth := 0.030
					if size <= 24 {
						bezelWidth = 0.065
					}
					edgeMask := (1.0 - smoothstep(-bezelWidth, -bezelWidth+0.018, -cardDist)) * cardAlpha
					edgeGrad := clamp01((fx + fy + 1.80) / 3.60)
					edgeCol := mixRGB(borderLight, borderDark, edgeGrad)
					col := mixRGB(base, edgeCol, edgeMask*0.92)

					// Subtle warm gold halo directly behind RS monogram.
					rsDist := sdMonogramRS(fx, fy, strokeHalf)
					if rsDist > 0 {
						glow := math.Exp(-rsDist*rsDist*14.0) * 0.16
						col = mixRGB(col, goldMid, glow)
					}

					// Subtle crisp dark drop shadow underneath RS monogram for tactile depth.
					shadowDist := sdMonogramRS(fx-0.012, fy-0.024, strokeHalf)
					shadowAlpha := (1.0 - smoothstep(-aaWidth*0.6, aaWidth*1.1, shadowDist)) * 0.55
					col = mixRGB(col, rgb{0.01, 0.01, 0.015}, shadowAlpha)

					// Brushed gold geometric RS fill with top-to-bottom metallic sheen.
					rsAlpha := 1.0 - smoothstep(-aaWidth*0.55, aaWidth*0.55, rsDist)
					if rsAlpha > 0 {
						gT := clamp01((fy + 0.44) / 0.88)
						var gCol rgb
						if gT < 0.45 {
							gCol = mixRGB(goldTop, goldMid, gT/0.45)
						} else {
							gCol = mixRGB(goldMid, goldBot, (gT-0.45)/0.55)
						}
						// Tiny diagonal brushed gleam.
						gleam := math.Exp(-math.Pow((fx*0.65+fy*0.75)+0.16, 2)*10.0) * 0.10
						gCol.r = clamp01(gCol.r + gleam)
						gCol.g = clamp01(gCol.g + gleam*0.92)
						gCol.b = clamp01(gCol.b + gleam*0.72)
						col = mixRGB(col, gCol, rsAlpha)
					}

					// Premultiplied accumulation for clean alpha edges.
					accR += col.r * cardAlpha
					accG += col.g * cardAlpha
					accB += col.b * cardAlpha
					accA += cardAlpha
				}
			}

			a := accA * invTotal
			if a <= 0.001 {
				img.SetNRGBA(px, py, color.NRGBA{0, 0, 0, 0})
				continue
			}
			r := clamp01((accR * invTotal) / a)
			g := clamp01((accG * invTotal) / a)
			b := clamp01((accB * invTotal) / a)
			img.SetNRGBA(px, py, color.NRGBA{
				R: uint8(math.Round(r * 255)),
				G: uint8(math.Round(g * 255)),
				B: uint8(math.Round(b * 255)),
				A: uint8(math.Round(clamp01(a) * 255)),
			})
		}
	}
	return img
}

func writeICO(path string, frames []iconFrame) error {
	var buf bytes.Buffer
	// ICONDIR header (6 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // idReserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // idType (1 = icon)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(frames)))

	offset := uint32(6 + len(frames)*16)
	for _, f := range frames {
		dim := byte(f.size)
		if f.size >= 256 {
			dim = 0 // Per ICO spec, 256px is encoded as 0.
		}
		buf.WriteByte(dim) // bWidth
		buf.WriteByte(dim) // bHeight
		buf.WriteByte(0)   // bColorCount
		buf.WriteByte(0)   // bReserved
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(f.png)))
		_ = binary.Write(&buf, binary.LittleEndian, offset)
		offset += uint32(len(f.png))
	}
	for _, f := range frames {
		buf.Write(f.png)
	}
	return writeFileAtomic(path, buf.Bytes())
}

type resEntry struct {
	id   uint32
	lang uint32
	data []byte
}

type resTypeGroup struct {
	typeID  uint32
	entries []resEntry
}

type coffReloc struct {
	virtualAddr uint32
	symbolIndex uint32
	relType     uint16
}

func buildGroupIconData(frames []iconFrame) []byte {
	var buf bytes.Buffer
	// GRPICONDIR (6 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // idReserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // idType
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(frames)))

	// GRPICONDIRENTRY (14 bytes each)
	for i, f := range frames {
		dim := byte(f.size)
		if f.size >= 256 {
			dim = 0
		}
		buf.WriteByte(dim)
		buf.WriteByte(dim)
		buf.WriteByte(0)
		buf.WriteByte(0)
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(f.png)))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(i+1)) // nID matches RT_ICON ID 1..N
	}
	return buf.Bytes()
}

// buildSyso constructs a valid 64-bit PE/COFF object file (.syso) containing a
// single .rsrc section with RT_ICON (3), RT_GROUP_ICON (14), and RT_MANIFEST (24).
func buildSyso(frames []iconFrame, manifest []byte) []byte {
	iconEntries := make([]resEntry, 0, len(frames))
	for i, f := range frames {
		iconEntries = append(iconEntries, resEntry{
			id:   uint32(i + 1),
			lang: langEnUS,
			data: f.png,
		})
	}
	// Resource type IDs must remain strictly sorted ascending: 3, 14, 24.
	groups := []resTypeGroup{
		{typeID: rtIcon, entries: iconEntries},
		{typeID: rtGroupIcon, entries: []resEntry{{id: 1, lang: langEnUS, data: buildGroupIconData(frames)}}},
		{typeID: rtManifest, entries: []resEntry{{id: 1, lang: langEnUS, data: manifest}}},
	}

	// Precompute exact offsets inside .rsrc:
	// [root dir]
	// [type subdirs...]
	// [lang subdirs...]
	// [IMAGE_RESOURCE_DATA_ENTRY...]
	// [aligned raw payloads...]
	const (
		dirHdrSize    = 16
		dirEntrySize  = 8
		dataEntrySize = 16
	)

	rootSize := dirHdrSize + len(groups)*dirEntrySize
	typeDirOffsets := make([]uint32, len(groups))
	cursor := uint32(rootSize)

	for i, g := range groups {
		typeDirOffsets[i] = cursor
		cursor += uint32(dirHdrSize + len(g.entries)*dirEntrySize)
	}

	langDirOffsets := make([][]uint32, len(groups))
	for i, g := range groups {
		langDirOffsets[i] = make([]uint32, len(g.entries))
		for j := range g.entries {
			langDirOffsets[i][j] = cursor
			cursor += uint32(dirHdrSize + dirEntrySize)
		}
	}

	dataEntryOffsets := make([][]uint32, len(groups))
	for i, g := range groups {
		dataEntryOffsets[i] = make([]uint32, len(g.entries))
		for j := range g.entries {
			dataEntryOffsets[i][j] = cursor
			cursor += dataEntrySize
		}
	}

	// Align payload section to 8 bytes.
	for cursor%8 != 0 {
		cursor++
	}

	payloadOffsets := make([][]uint32, len(groups))
	for i, g := range groups {
		payloadOffsets[i] = make([]uint32, len(g.entries))
		for j, e := range g.entries {
			payloadOffsets[i][j] = cursor
			cursor += uint32(len(e.data))
			for cursor%8 != 0 {
				cursor++
			}
		}
	}

	var rsrc bytes.Buffer
	writeDirHdr := func(numID uint16) {
		_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0)) // Characteristics
		_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0)) // TimeDateStamp
		_ = binary.Write(&rsrc, binary.LittleEndian, uint16(0)) // MajorVersion
		_ = binary.Write(&rsrc, binary.LittleEndian, uint16(0)) // MinorVersion
		_ = binary.Write(&rsrc, binary.LittleEndian, uint16(0)) // NumberOfNamedEntries
		_ = binary.Write(&rsrc, binary.LittleEndian, numID)     // NumberOfIdEntries
	}
	writeDirEntry := func(id uint32, offset uint32, isSubdir bool) {
		val := offset
		if isSubdir {
			val |= 0x80000000
		}
		_ = binary.Write(&rsrc, binary.LittleEndian, id)
		_ = binary.Write(&rsrc, binary.LittleEndian, val)
	}

	// Level 0: Root directory
	writeDirHdr(uint16(len(groups)))
	for i, g := range groups {
		writeDirEntry(g.typeID, typeDirOffsets[i], true)
	}

	// Level 1: Resource type directories (IDs within each type)
	for i, g := range groups {
		writeDirHdr(uint16(len(g.entries)))
		for j, e := range g.entries {
			writeDirEntry(e.id, langDirOffsets[i][j], true)
		}
	}

	// Level 2: Language directories
	for i, g := range groups {
		for j, e := range g.entries {
			writeDirHdr(1)
			writeDirEntry(e.lang, dataEntryOffsets[i][j], false)
		}
	}

	// Resource Data Entries + matching ADDR32NB relocations referencing .rsrc symbol (index 0)
	relocs := make([]coffReloc, 0)
	for i, g := range groups {
		for j, e := range g.entries {
			entryPos := uint32(rsrc.Len())
			_ = binary.Write(&rsrc, binary.LittleEndian, payloadOffsets[i][j]) // OffsetToData (relocated)
			_ = binary.Write(&rsrc, binary.LittleEndian, uint32(len(e.data)))  // Size
			_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0))            // CodePage
			_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0))            // Reserved
			relocs = append(relocs, coffReloc{
				virtualAddr: entryPos,
				symbolIndex: 0,
				relType:     imageRelAMD64Addr32NB,
			})
		}
	}

	// Align to payload start and write payloads
	for rsrc.Len()%8 != 0 {
		rsrc.WriteByte(0)
	}
	for _, g := range groups {
		for _, e := range g.entries {
			rsrc.Write(e.data)
			for rsrc.Len()%8 != 0 {
				rsrc.WriteByte(0)
			}
		}
	}

	rsrcBytes := rsrc.Bytes()
	const (
		coffHdrSize = 20
		secHdrSize  = 40
		rawOffset   = coffHdrSize + secHdrSize
	)
	relocOffset := uint32(rawOffset + len(rsrcBytes))
	symOffset := relocOffset + uint32(len(relocs)*10)

	var out bytes.Buffer
	// IMAGE_FILE_HEADER (20 bytes)
	_ = binary.Write(&out, binary.LittleEndian, imageFileMachineAMD64) // Machine
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))             // NumberOfSections
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))             // TimeDateStamp
	_ = binary.Write(&out, binary.LittleEndian, symOffset)             // PointerToSymbolTable
	_ = binary.Write(&out, binary.LittleEndian, uint32(1))             // NumberOfSymbols
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))             // SizeOfOptionalHeader
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))             // Characteristics

	// IMAGE_SECTION_HEADER ".rsrc" (40 bytes)
	var secName [8]byte
	copy(secName[:], ".rsrc")
	out.Write(secName[:])
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))                             // VirtualSize
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))                             // VirtualAddress
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(rsrcBytes)))                // SizeOfRawData
	_ = binary.Write(&out, binary.LittleEndian, uint32(rawOffset))                     // PointerToRawData
	_ = binary.Write(&out, binary.LittleEndian, relocOffset)                           // PointerToRelocations
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))                             // PointerToLinenumbers
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(relocs)))                   // NumberOfRelocations
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))                             // NumberOfLinenumbers
	_ = binary.Write(&out, binary.LittleEndian, imageScnCntInitData|imageScnMemRead)   // Characteristics

	// .rsrc raw data
	out.Write(rsrcBytes)

	// COFF relocation table (10 bytes per entry)
	for _, rel := range relocs {
		_ = binary.Write(&out, binary.LittleEndian, rel.virtualAddr)
		_ = binary.Write(&out, binary.LittleEndian, rel.symbolIndex)
		_ = binary.Write(&out, binary.LittleEndian, rel.relType)
	}

	// COFF symbol table (18 bytes): single .rsrc section symbol
	out.Write(secName[:])
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))          // Value
	_ = binary.Write(&out, binary.LittleEndian, int16(1))           // SectionNumber (1-based)
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))          // Type
	out.WriteByte(imageSymClassStatic)                              // StorageClass
	out.WriteByte(0)                                                // NumberOfAuxSymbols

	// Empty COFF string table (4-byte size header)
	_ = binary.Write(&out, binary.LittleEndian, uint32(4))

	return out.Bytes()
}

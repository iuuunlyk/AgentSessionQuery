package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf16"
)

const (
	machineI386  uint16 = 0x014C
	machineAMD64 uint16 = 0x8664
	machineARM64 uint16 = 0xAA64

	relI386DIR32NB   uint16 = 0x0007
	relAMD64ADDR32NB uint16 = 0x0003
	relARM64ADDR32NB uint16 = 0x0002

	scnCntInitializedData uint32 = 0x00000040
	scnMemRead            uint32 = 0x40000000
	symClassStatic        uint8  = 3

	rtVersion uint32 = 16
	langEnUS  uint32 = 0x0409

	vsFFISignature    uint32 = 0xFEEF04BD
	vsFFIStrucVersion uint32 = 0x00010000
	vsFFIFileFlagsMsk uint32 = 0x0000003F
	vosNTWindows32    uint32 = 0x00040004
	vftApp            uint32 = 0x00000001
)

var reAppVersion = regexp.MustCompile(`const\s+AppVersion\s*=\s*"([^"]+)"`)

type kvString struct {
	Key   string
	Value string
}

type versionMeta struct {
	Numeric        [4]uint16
	ProductVersion string
	CompanyName    string
	FileDesc       string
	InternalName   string
	OriginalFile   string
	ProductName    string
}

func main() {
	var (
		versionFlag        string
		productVersionFlag string
		argsFileFlag       string
		archFlag           string
		outFlag            string
	)
	flag.StringVar(&versionFlag, "version", "", "Version string (e.g. v2.0.1 or v2.0.0+dev); defaults to AppVersion from -args-file")
	flag.StringVar(&productVersionFlag, "product-version", "", "Optional ProductVersion string override (defaults to -version)")
	flag.StringVar(&argsFileFlag, "args-file", filepath.Join("internal", "cli", "args.go"), "Go source file declaring const AppVersion")
	flag.StringVar(&archFlag, "arch", runtime.GOARCH, "Target Windows architecture: amd64, arm64, 386")
	flag.StringVar(&outFlag, "out", "", "Output .syso file path (required)")
	flag.Parse()

	if strings.TrimSpace(outFlag) == "" {
		fmt.Fprintln(os.Stderr, "genversioninfo: -out is required")
		os.Exit(2)
	}

	verStr := strings.TrimSpace(versionFlag)
	if verStr == "" {
		var err error
		verStr, err = readAppVersion(argsFileFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "genversioninfo: %v\n", err)
			os.Exit(1)
		}
	}

	numVer, err := parseNumericVersion(verStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "genversioninfo: invalid version %q: %v\n", verStr, err)
		os.Exit(1)
	}

	prodVer := strings.TrimSpace(productVersionFlag)
	if prodVer == "" {
		prodVer = verStr
	}

	meta := versionMeta{
		Numeric:        numVer,
		ProductVersion: prodVer,
		CompanyName:    "AgentsSessionQuery",
		FileDesc:       "AgentsSessionQuery (asq) - Local Multi-Agent Session Query CLI",
		InternalName:   "asq",
		OriginalFile:   "asq.exe",
		ProductName:    "AgentsSessionQuery (asq)",
	}

	coff, err := buildVersionCOFF(archFlag, meta)
	if err != nil {
		fmt.Fprintf(os.Stderr, "genversioninfo: %v\n", err)
		os.Exit(1)
	}

	if err := os.MkdirAll(filepath.Dir(outFlag), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "genversioninfo: mkdir: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(outFlag, coff, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "genversioninfo: write %s: %v\n", outFlag, err)
		os.Exit(1)
	}
}

func readAppVersion(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	m := reAppVersion.FindSubmatch(raw)
	if len(m) != 2 {
		return "", fmt.Errorf("const AppVersion not found in %s", path)
	}
	return strings.TrimSpace(string(m[1])), nil
}

func parseNumericVersion(raw string) ([4]uint16, error) {
	var out [4]uint16
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if idx := strings.IndexAny(s, "+-"); idx >= 0 {
		s = s[:idx]
	}
	if s == "" {
		return out, errors.New("empty numeric version")
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 4 {
		return out, fmt.Errorf("expected 2 to 4 numeric segments, got %d (%q)", len(parts), s)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 65535 {
			return out, fmt.Errorf("segment %q out of uint16 range", p)
		}
		out[i] = uint16(n)
	}
	return out, nil
}

func archConstants(arch string) (machine uint16, relType uint16, err error) {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "amd64":
		return machineAMD64, relAMD64ADDR32NB, nil
	case "arm64":
		return machineARM64, relARM64ADDR32NB, nil
	case "386":
		return machineI386, relI386DIR32NB, nil
	default:
		return 0, 0, fmt.Errorf("unsupported arch %q (expected amd64, arm64, 386)", arch)
	}
}

func buildVersionCOFF(arch string, meta versionMeta) ([]byte, error) {
	machine, relType, err := archConstants(arch)
	if err != nil {
		return nil, err
	}

	verPayload := buildVSVersionInfo(meta)
	rsrcSection := buildRsrcSection(verPayload)

	const (
		coffHeaderSize    = 20
		sectionHeaderSize = 40
		relocSize         = 10
		dataEntryOffset   = 72 // Offset of IMAGE_RESOURCE_DATA_ENTRY.OffsetToData within .rsrc
	)

	rawDataOffset := uint32(coffHeaderSize + sectionHeaderSize)
	relocOffset := rawDataOffset + uint32(len(rsrcSection))
	symTableOffset := relocOffset + relocSize

	var buf bytes.Buffer
	// 1. COFF File Header (20 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, machine)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))       // NumberOfSections
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))       // TimeDateStamp (deterministic)
	_ = binary.Write(&buf, binary.LittleEndian, symTableOffset)  // PointerToSymbolTable
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))       // NumberOfSymbols
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))       // SizeOfOptionalHeader
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))       // Characteristics

	// 2. Section Header for ".rsrc" (40 bytes)
	var secName [8]byte
	copy(secName[:], ".rsrc")
	buf.Write(secName[:])
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                         // VirtualSize
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                         // VirtualAddress
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(rsrcSection)))          // SizeOfRawData
	_ = binary.Write(&buf, binary.LittleEndian, rawDataOffset)                     // PointerToRawData
	_ = binary.Write(&buf, binary.LittleEndian, relocOffset)                       // PointerToRelocations
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                         // PointerToLinenumbers
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))                         // NumberOfRelocations
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))                         // NumberOfLinenumbers
	_ = binary.Write(&buf, binary.LittleEndian, scnCntInitializedData|scnMemRead)  // Characteristics

	// 3. ".rsrc" Section Data
	buf.Write(rsrcSection)

	// 4. COFF Relocation (10 bytes): relocate IMAGE_RESOURCE_DATA_ENTRY.OffsetToData relative to .rsrc
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataEntryOffset)) // VirtualAddress
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))               // SymbolTableIndex (.rsrc)
	_ = binary.Write(&buf, binary.LittleEndian, relType)                 // Type

	// 5. COFF Symbol Table (18 bytes): single static symbol ".rsrc"
	buf.Write(secName[:])
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))       // Value
	_ = binary.Write(&buf, binary.LittleEndian, int16(1))        // SectionNumber (1-based)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))       // Type
	_ = binary.Write(&buf, binary.LittleEndian, symClassStatic)  // StorageClass
	_ = binary.Write(&buf, binary.LittleEndian, uint8(0))        // NumberOfAuxSymbols

	// 6. COFF String Table (4 bytes minimum length field)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(4))

	return buf.Bytes(), nil
}

func buildRsrcSection(versionPayload []byte) []byte {
	const (
		dirSize           = 16
		entrySize         = 8
		level1Offset      = 0
		level2Offset      = level1Offset + dirSize + entrySize // 24
		level3Offset      = level2Offset + dirSize + entrySize // 48
		dataEntryOffset   = level3Offset + dirSize + entrySize // 72
		payloadDataOffset = dataEntryOffset + 16               // 88
		dirFlag           = uint32(0x80000000)
	)

	var buf bytes.Buffer
	writeDir := func(id uint32, target uint32) {
		_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // Characteristics
		_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // TimeDateStamp
		_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // MajorVersion
		_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // MinorVersion
		_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // NumberOfNamedEntries
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // NumberOfIdEntries
		_ = binary.Write(&buf, binary.LittleEndian, id)        // Name / ID
		_ = binary.Write(&buf, binary.LittleEndian, target)    // OffsetToData
	}

	// Level 1: RT_VERSION (16) -> Level 2
	writeDir(rtVersion, dirFlag|level2Offset)
	// Level 2: Resource ID 1 -> Level 3
	writeDir(1, dirFlag|level3Offset)
	// Level 3: Language en-US (0x0409) -> Data Entry
	writeDir(langEnUS, dataEntryOffset)

	// IMAGE_RESOURCE_DATA_ENTRY (16 bytes) at offset 72
	_ = binary.Write(&buf, binary.LittleEndian, uint32(payloadDataOffset))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(versionPayload)))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // CodePage
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // Reserved

	// Payload at offset 88
	buf.Write(versionPayload)
	pad4(&buf)
	return buf.Bytes()
}

func buildVSVersionInfo(meta versionMeta) []byte {
	fileVerStr := fmt.Sprintf("%d.%d.%d.%d", meta.Numeric[0], meta.Numeric[1], meta.Numeric[2], meta.Numeric[3])

	// Build VS_FIXEDFILEINFO (52 bytes)
	var ffi bytes.Buffer
	verMS := (uint32(meta.Numeric[0]) << 16) | uint32(meta.Numeric[1])
	verLS := (uint32(meta.Numeric[2]) << 16) | uint32(meta.Numeric[3])
	_ = binary.Write(&ffi, binary.LittleEndian, vsFFISignature)
	_ = binary.Write(&ffi, binary.LittleEndian, vsFFIStrucVersion)
	_ = binary.Write(&ffi, binary.LittleEndian, verMS) // dwFileVersionMS
	_ = binary.Write(&ffi, binary.LittleEndian, verLS) // dwFileVersionLS
	_ = binary.Write(&ffi, binary.LittleEndian, verMS) // dwProductVersionMS
	_ = binary.Write(&ffi, binary.LittleEndian, verLS) // dwProductVersionLS
	_ = binary.Write(&ffi, binary.LittleEndian, vsFFIFileFlagsMsk)
	_ = binary.Write(&ffi, binary.LittleEndian, uint32(0)) // dwFileFlags
	_ = binary.Write(&ffi, binary.LittleEndian, vosNTWindows32)
	_ = binary.Write(&ffi, binary.LittleEndian, vftApp)
	_ = binary.Write(&ffi, binary.LittleEndian, uint32(0)) // dwFileSubtype
	_ = binary.Write(&ffi, binary.LittleEndian, uint32(0)) // dwFileDateMS
	_ = binary.Write(&ffi, binary.LittleEndian, uint32(0)) // dwFileDateLS

	entries := []kvString{
		{Key: "CompanyName", Value: meta.CompanyName},
		{Key: "FileDescription", Value: meta.FileDesc},
		{Key: "FileVersion", Value: fileVerStr},
		{Key: "InternalName", Value: meta.InternalName},
		{Key: "OriginalFilename", Value: meta.OriginalFile},
		{Key: "ProductName", Value: meta.ProductName},
		{Key: "ProductVersion", Value: meta.ProductVersion},
	}

	var strNodes [][]byte
	for _, kv := range entries {
		strNodes = append(strNodes, buildVersionString(kv.Key, kv.Value))
	}
	strTable := buildVersionBlock("040904b0", 1, nil, 0, strNodes)
	strFileInfo := buildVersionBlock("StringFileInfo", 1, nil, 0, [][]byte{strTable})

	var transVal bytes.Buffer
	_ = binary.Write(&transVal, binary.LittleEndian, uint16(0x0409)) // en-US
	_ = binary.Write(&transVal, binary.LittleEndian, uint16(0x04B0)) // Unicode (1200)
	varNode := buildVersionBlock("Translation", 0, transVal.Bytes(), uint16(transVal.Len()), nil)
	varFileInfo := buildVersionBlock("VarFileInfo", 1, nil, 0, [][]byte{varNode})

	return buildVersionBlock("VS_VERSION_INFO", 0, ffi.Bytes(), uint16(ffi.Len()), [][]byte{strFileInfo, varFileInfo})
}

func buildVersionString(key, val string) []byte {
	encodedVal := encodeUTF16Null(val)
	wordCount := uint16(len(encodedVal) / 2)
	return buildVersionBlock(key, 1, encodedVal, wordCount, nil)
}

func buildVersionBlock(key string, wType uint16, value []byte, wValueLength uint16, children [][]byte) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // wLength placeholder
	_ = binary.Write(&buf, binary.LittleEndian, wValueLength)
	_ = binary.Write(&buf, binary.LittleEndian, wType)
	buf.Write(encodeUTF16Null(key))
	if len(value) > 0 || len(children) > 0 {
		pad4(&buf)
	}
	if len(value) > 0 {
		buf.Write(value)
	}
	for i, child := range children {
		if i > 0 || len(value) > 0 {
			pad4(&buf)
		}
		buf.Write(child)
	}
	b := buf.Bytes()
	binary.LittleEndian.PutUint16(b[0:2], uint16(len(b)))
	return b
}

func encodeUTF16Null(s string) []byte {
	u := utf16.Encode([]rune(s))
	u = append(u, 0)
	var buf bytes.Buffer
	for _, code := range u {
		_ = binary.Write(&buf, binary.LittleEndian, code)
	}
	return buf.Bytes()
}

func pad4(buf *bytes.Buffer) {
	for buf.Len()%4 != 0 {
		buf.WriteByte(0)
	}
}

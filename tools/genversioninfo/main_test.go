package main

import (
	"debug/pe"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestParseNumericVersion(t *testing.T) {
	cases := []struct {
		in   string
		want [4]uint16
		err  bool
	}{
		{in: "v2.0.0", want: [4]uint16{2, 0, 0, 0}},
		{in: "v2.0.0+dev", want: [4]uint16{2, 0, 0, 0}},
		{in: "v2.0.1", want: [4]uint16{2, 0, 1, 0}},
		{in: "2.3.4.5", want: [4]uint16{2, 3, 4, 5}},
		{in: "v1.2-rc1", want: [4]uint16{1, 2, 0, 0}},
		{in: "invalid", err: true},
		{in: "v2", err: true},
		{in: "v70000.0.0", err: true},
	}

	for _, tc := range cases {
		got, err := parseNumericVersion(tc.in)
		if tc.err {
			if err == nil {
				t.Errorf("parseNumericVersion(%q) expected error, got %v", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseNumericVersion(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parseNumericVersion(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestReadAppVersion(t *testing.T) {
	argsPath := filepath.Join("..", "..", "internal", "cli", "args.go")
	ver, err := readAppVersion(argsPath)
	if err != nil {
		t.Fatalf("readAppVersion(%s): %v", argsPath, err)
	}
	if !strings.HasPrefix(ver, "v") {
		t.Fatalf("expected AppVersion starting with 'v', got %q", ver)
	}
	if _, err := parseNumericVersion(ver); err != nil {
		t.Fatalf("AppVersion %q failed numeric parse: %v", ver, err)
	}
}

func TestBuildVersionCOFFStructure(t *testing.T) {
	meta := versionMeta{
		Numeric:        [4]uint16{2, 0, 1, 0},
		ProductVersion: "v2.0.1",
		CompanyName:    "AgentsSessionQuery",
		FileDesc:       "AgentsSessionQuery (asq) - Local Multi-Agent Session Query CLI",
		InternalName:   "asq",
		OriginalFile:   "asq.exe",
		ProductName:    "AgentsSessionQuery (asq)",
	}
	raw, err := buildVersionCOFF("amd64", meta)
	if err != nil {
		t.Fatalf("buildVersionCOFF: %v", err)
	}

	// Verify COFF header fields
	if got := binary.LittleEndian.Uint16(raw[0:2]); got != machineAMD64 {
		t.Fatalf("machine = 0x%x, want 0x%x", got, machineAMD64)
	}
	if got := binary.LittleEndian.Uint16(raw[2:4]); got != 1 {
		t.Fatalf("sections = %d, want 1", got)
	}

	// Write to temp file and verify Go's debug/pe can parse the COFF object cleanly
	tmp := filepath.Join(t.TempDir(), "rsrc_windows_amd64.syso")
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		t.Fatalf("write syso: %v", err)
	}
	// Quick sanity check that VS_FIXEDFILEINFO signature and UTF-16 ProductVersion exist
	sig := make([]byte, 4)
	binary.LittleEndian.PutUint32(sig, vsFFISignature)
	if !containsBytes(raw, sig) {
		t.Fatalf("VS_FIXEDFILEINFO signature not found in generated .syso")
	}
	wantProd := encodeUTF16Null("v2.0.1")
	if !containsBytes(raw, wantProd) {
		t.Fatalf("ProductVersion UTF-16LE bytes not found in generated .syso")
	}

	// Confirm Go standard library debug/pe FileHeader machine matches
	var fh pe.FileHeader
	if err := binary.Read(strings.NewReader(string(raw[:20])), binary.LittleEndian, &fh); err != nil {
		t.Fatalf("read FileHeader: %v", err)
	}
	if fh.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || fh.NumberOfSections != 1 || fh.NumberOfSymbols != 1 {
		t.Fatalf("unexpected COFF FileHeader: %+v", fh)
	}

	// Verify UTF-16 FileVersion "2.0.1.0" is embedded
	wantFV := utf16Bytes("2.0.1.0")
	if !containsBytes(raw, wantFV) {
		t.Fatalf("FileVersion 2.0.1.0 UTF-16LE bytes not found in generated .syso")
	}
}

func utf16Bytes(s string) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, len(u)*2)
	for i, c := range u {
		binary.LittleEndian.PutUint16(out[i*2:], c)
	}
	return out
}

func containsBytes(haystack, needle []byte) bool {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return false
	}
	for i := 0; i <= len(haystack)-len(needle); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

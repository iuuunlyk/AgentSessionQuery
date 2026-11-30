package cli

import (
	"strconv"
	"strings"
)

// Unicode East Asian Ambiguous (A) BMP ranges (matches v1.7.5 asq.ps1 specification).
const ambiguousWidthSpec = `
00A1 00A4 00A7-00A8 00AA 00AD-00AE 00B0-00B4 00B6-00BA 00BC-00BF 00C6 00D0
00D7-00D8 00DE-00E1 00E6 00E8-00EA 00EC-00ED 00F0 00F2-00F3 00F7-00FA 00FC
00FE 0101 0111 0113 011B 0126-0127 012B 0131-0133 0138 013F-0142 0144
0148-014B 014D 0152-0153 0166-0167 016B 01CE 01D0 01D2 01D4 01D6 01D8 01DA
01DC 0251 0261 02C4 02C7 02C9-02CB 02CD 02D0 02D8-02DB 02DD 02DF 0300-036F
0391-03A1 03A3-03A9 03B1-03C1 03C3-03C9 0401 0410-044F 0451 2010 2013-2016
2018-2019 201C-201D 2020-2022 2024-2027 2030 2032-2033 2035 203B 203E 2074
207F 2081-2084 20AC 2103 2105 2109 2113 2116 2121-2122 2126 212B 2153-2154
215B-215E 2160-216B 2170-2179 2189 2190-2199 21B8-21B9 21D2 21D4 21E7 2200
2202-2203 2207-2208 220B 220F 2211 2215 221A 221D-2220 2223 2225 2227-222C
222E 2234-2237 223C-223D 2248 224C 2252 2260-2261 2264-2267 226A-226B
226E-226F 2282-2283 2286-2287 2295 2299 22A5 22BF 2312 2460-24E9 24EB-254B
2550-2573 2580-258F 2592-2595 25A0-25A1 25A3-25A9 25B2-25B3 25B6-25B7
25BC-25BD 25C0-25C1 25C6-25C8 25CB 25CE-25D1 25E2-25E5 25EF 2605-2606 2609
260E-260F 261C 261E 2640 2642 2660-2661 2663-2665 2667-266A 266C-266D 266F
269E-269F 26BF 26C6-26CD 26CF-26D3 26D5-26E1 26E3 26E8-26E9 26EB-26F1 26F4
26F6-26F9 26FB-26FC 26FE-26FF 273D 2776-277F 2B56-2B59 3248-324F E000-F8FF
FE00-FE0F FFFD
`

var ambiguousWidthSet map[rune]struct{}

func init() {
	ambiguousWidthSet = make(map[rune]struct{}, 7500)
	for _, tok := range strings.Fields(ambiguousWidthSpec) {
		parts := strings.Split(tok, "-")
		lo, err := strconv.ParseInt(parts[0], 16, 32)
		if err != nil {
			continue
		}
		hi := lo
		if len(parts) > 1 {
			if v, err := strconv.ParseInt(parts[1], 16, 32); err == nil {
				hi = v
			}
		}
		for cp := lo; cp <= hi; cp++ {
			ambiguousWidthSet[rune(cp)] = struct{}{}
		}
	}
}

func isAmbiguousWidth(r rune) bool {
	_, ok := ambiguousWidthSet[r]
	return ok
}

// splitDisplayClusters groups runes into terminal grapheme-like clusters so emoji keycap
// sequences (e.g. '1' + U+FE0F + U+20E3) and ZWJ / variation-selector sequences are measured
// and truncated atomically as 2-column units (fixes the v1.7.5 dual-width drift).
func splitDisplayClusters(s string) []string {
	runes := []rune(s)
	var clusters []string
	for i := 0; i < len(runes); {
		j := i + 1
		for j < len(runes) {
			r := runes[j]
			if r == 0xFE0F || r == 0xFE0E || r == 0x20E3 || (r >= 0x0300 && r <= 0x036F) || (r >= 0x1F3FB && r <= 0x1F3FF) {
				j++
				continue
			}
			if r == 0x200D && j+1 < len(runes) {
				j += 2
				continue
			}
			break
		}
		clusters = append(clusters, string(runes[i:j]))
		i = j
	}
	return clusters
}

func clusterDisplayWidth(cluster string) int {
	runes := []rune(cluster)
	if len(runes) == 0 {
		return 0
	}
	if len(runes) > 1 {
		for _, r := range runes {
			if r == 0xFE0F || r == 0x20E3 || r >= 0x1F000 {
				return 2
			}
		}
	}
	r0 := runes[0]
	if r0 <= 0x7F {
		return 1
	}
	if isAmbiguousWidth(r0) {
		return 1
	}
	return 2
}

// TextDisplayWidth computes unified terminal column width across all views and column sizing.
func TextDisplayWidth(s string) int {
	if s == "" {
		return 0
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " ")
	w := 0
	for _, cl := range splitDisplayClusters(s) {
		w += clusterDisplayWidth(cl)
	}
	return w
}

// ColumnWidth computes adaptive column width clamped to maxWidth.
func ColumnWidth(header string, values []string, maxWidth int) int {
	w := TextDisplayWidth(header)
	for _, v := range values {
		cw := TextDisplayWidth(v)
		if cw > w {
			w = cw
		}
	}
	if maxWidth > 0 && w > maxWidth {
		return maxWidth
	}
	return w
}

// FormatCell truncates (end or middle) and pads text to exact display width.
func FormatCell(text string, width int, mode string, alignRight bool) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", " "), "\n", " ")
	clusters := splitDisplayClusters(text)
	totalW := 0
	widths := make([]int, len(clusters))
	for i, cl := range clusters {
		cw := clusterDisplayWidth(cl)
		widths[i] = cw
		totalW += cw
	}

	if totalW <= width {
		pad := strings.Repeat(" ", width-totalW)
		if alignRight {
			return pad + text
		}
		return text + pad
	}

	const ellipsis = "..."
	const ellipsisW = 3
	if width <= ellipsisW {
		return ellipsis[:width]
	}

	if mode == "middle" {
		targetW := width - ellipsisW
		leftTarget := targetW / 2
		rightTarget := targetW - leftTarget

		var leftB strings.Builder
		leftW := 0
		for i, cl := range clusters {
			if leftW+widths[i] > leftTarget {
				break
			}
			leftB.WriteString(cl)
			leftW += widths[i]
		}

		var rightParts []string
		rightW := 0
		for i := len(clusters) - 1; i >= 0; i-- {
			if rightW+widths[i] > rightTarget {
				break
			}
			rightParts = append(rightParts, clusters[i])
			rightW += widths[i]
		}
		var rightB strings.Builder
		for i := len(rightParts) - 1; i >= 0; i-- {
			rightB.WriteString(rightParts[i])
		}

		res := leftB.String() + ellipsis + rightB.String()
		resW := leftW + ellipsisW + rightW
		if resW < width {
			res += strings.Repeat(" ", width-resW)
		}
		return res
	}

	var b strings.Builder
	curW := 0
	for i, cl := range clusters {
		if curW+widths[i]+ellipsisW > width {
			break
		}
		b.WriteString(cl)
		curW += widths[i]
	}
	res := b.String() + ellipsis
	finalW := curW + ellipsisW
	if finalW < width {
		pad := strings.Repeat(" ", width-finalW)
		if alignRight {
			return pad + res
		}
		return res + pad
	}
	return res
}

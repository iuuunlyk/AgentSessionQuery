//go:build !windows

package codex

import "golang.org/x/text/encoding/simplifiedchinese"

func encodeCP936(s string) ([]byte, bool) {
	b, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(s))
	if err != nil {
		return nil, false
	}
	return b, true
}

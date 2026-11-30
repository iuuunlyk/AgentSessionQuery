package adapter

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/iuuunlyk/AgentSessionQuery/internal/index"
	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
)

// CollectOptions configures a single source adapter collection run.
type CollectOptions struct {
	RootPath string
	DbPath   string
	Cache    *index.Store
	NoCache  bool
}

// CollectResult returns collected sessions, source health, and cache telemetry.
type CollectResult struct {
	Health       model.SourceHealth
	Sessions     []model.Session
	CacheHits    int
	CacheUpdated int
}

// Adapter is the plugin contract for each AI coding client.
type Adapter interface {
	Name() string
	Label() string
	Collect(opts CollectOptions) (CollectResult, error)
}

// ScanLines streams a file line-by-line with no fixed max line length limit.
func ScanLines(path string, fn func(line []byte)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	reader := bufio.NewReaderSize(f, 64*1024)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			line = bytes.TrimRight(line, "\r\n")
			if len(line) > 0 {
				fn(line)
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

// AsInt64 converts arbitrary JSON number/string values into int64.
func AsInt64(v any) (int64, bool) {
	if v == nil {
		return 0, false
	}
	switch x := v.(type) {
	case float64:
		return int64(x), true
	case int64:
		return x, true
	case int:
		return int64(x), true
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, true
		}
		if f, err := x.Float64(); err == nil {
			return int64(f), true
		}
		return 0, false
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return i, true
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return int64(f), true
		}
		return 0, false
	default:
		return 0, false
	}
}

// AsFloat64 converts arbitrary JSON number/string values into float64.
func AsFloat64(v any) (float64, bool) {
	if v == nil {
		return 0, false
	}
	switch x := v.(type) {
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

// FirstMapInt64 returns the first present non-negative int64 among keys.
func FirstMapInt64(m map[string]any, keys ...string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	for _, k := range keys {
		if raw, ok := m[k]; ok && raw != nil {
			if n, ok := AsInt64(raw); ok {
				return n, true
			}
		}
	}
	return 0, false
}

// FirstMapPositiveInt64 returns the first >0 value, falling back to first present value.
func FirstMapPositiveInt64(m map[string]any, keys ...string) int64 {
	if m == nil {
		return 0
	}
	for _, k := range keys {
		if raw, ok := m[k]; ok && raw != nil {
			if n, ok := AsInt64(raw); ok && n > 0 {
				return n
			}
		}
	}
	for _, k := range keys {
		if raw, ok := m[k]; ok && raw != nil {
			if n, ok := AsInt64(raw); ok {
				if n < 0 {
					return 0
				}
				return n
			}
		}
	}
	return 0
}

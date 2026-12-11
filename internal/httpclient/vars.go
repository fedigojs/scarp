package httpclient

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var placeholderRe = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// resolver substitutes {{name}} placeholders using file variables, the selected environment and
// a few dynamic variables ($uuid, $timestamp, $isoTimestamp, $randomInt, $processEnv, $dotenv).
type resolver struct {
	fileVars map[string]string
	envVars  map[string]string
	dotenv   map[string]string
	now      func() time.Time
}

const maxVarDepth = 10

func (r *resolver) resolve(s string) (string, error) {
	return r.resolveDepth(s, 0)
}

func (r *resolver) resolveDepth(s string, depth int) (string, error) {
	if depth > maxVarDepth {
		return "", fmt.Errorf("variables nest too deeply (cycle?) in %q", s)
	}
	var firstErr error
	out := placeholderRe.ReplaceAllStringFunc(s, func(m string) string {
		if firstErr != nil {
			return m
		}
		expr := strings.TrimSpace(placeholderRe.FindStringSubmatch(m)[1])
		v, err := r.lookup(expr, depth)
		if err != nil {
			firstErr = err
			return m
		}
		return v
	})
	return out, firstErr
}

func (r *resolver) lookup(expr string, depth int) (string, error) {
	if strings.HasPrefix(expr, "$") {
		return r.dynamic(expr)
	}
	if v, ok := r.fileVars[expr]; ok {
		return r.resolveDepth(v, depth+1)
	}
	if v, ok := r.envVars[expr]; ok {
		return r.resolveDepth(v, depth+1)
	}
	return "", fmt.Errorf("unknown variable {{%s}} (define it with @%s = … or in http-client.env.json)", expr, expr)
}

func (r *resolver) dynamic(expr string) (string, error) {
	fields := strings.Fields(expr)
	name := fields[0]
	switch name {
	case "$uuid", "$random.uuid":
		return newUUID(), nil
	case "$timestamp":
		return strconv.FormatInt(r.now().Unix(), 10), nil
	case "$isoTimestamp":
		return r.now().UTC().Format(time.RFC3339), nil
	case "$randomInt", "$random.integer":
		lo, hi := int64(0), int64(1000)
		if len(fields) == 3 {
			a, err1 := strconv.ParseInt(fields[1], 10, 64)
			b, err2 := strconv.ParseInt(fields[2], 10, 64)
			if err1 == nil && err2 == nil && b > a {
				lo, hi = a, b
			}
		}
		n, err := rand.Int(rand.Reader, big.NewInt(hi-lo))
		if err != nil {
			return "", err
		}
		return strconv.FormatInt(lo+n.Int64(), 10), nil
	case "$processEnv":
		if len(fields) != 2 {
			return "", fmt.Errorf("usage: {{$processEnv NAME}}")
		}
		return os.Getenv(fields[1]), nil
	case "$dotenv":
		if len(fields) != 2 {
			return "", fmt.Errorf("usage: {{$dotenv NAME}}")
		}
		return r.dotenv[fields[1]], nil
	}
	return "", fmt.Errorf("unknown dynamic variable {{%s}}", expr)
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

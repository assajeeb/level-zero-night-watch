package rules

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestCompileDebug(t *testing.T) {
	txt := os.Getenv("CXTEXT")
	if txt == "" {
		t.Skip()
	}
	c, err := CompileText(txt)
	b, _ := json.Marshal(c)
	t.Logf("err=%v\n%s", err, b)
}

func TestCompileDebugFeat(t *testing.T) {
	s := os.Getenv("CXFEAT")
	if s == "" {
		t.Skip()
	}
	t.Logf("kinds=%b keys=%v", cxKinds(s), cxExplicitKeys(s))
	f, ok := cxFeature(s, 10, nil)
	t.Logf("%q %v", f, ok)
}

func TestCompileDebugFile(t *testing.T) {
	fn := os.Getenv("CXFILE")
	if fn == "" {
		t.Skip()
	}
	b, _ := os.ReadFile(fn)
	for _, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		c, err := CompileText(line)
		js, _ := json.Marshal(c)
		t.Logf("\n%s\n  => err=%v %s", line, err, js)
	}
}

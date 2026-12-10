// Command llmprobe measures the AI fallback: for each rule text on stdin it
// asks the model and compares with the deterministic compiler (when it
// accepts the text). Needs OPENROUTER_API_KEY. Dev tool only.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/assajeeb/nightwatch/internal/llm"
	"github.com/assajeeb/nightwatch/internal/rules"
)

func main() {
	model := flag.String("model", "deepseek/deepseek-v4.1-flash", "model id")
	timeout := flag.Duration("timeout", 4*time.Second, "per-call timeout")
	flag.Parse()
	c := llm.New(os.Getenv("OPENROUTER_API_KEY"), *model, "https://openrouter.ai/api/v1/chat/completions", *timeout)
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var n, ok, same, diff, fail int
	var total time.Duration
	for sc.Scan() {
		t := strings.TrimSpace(sc.Text())
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		n++
		start := time.Now()
		got, good := c.Compile(t)
		d := time.Since(start)
		total += d
		want, err := rules.CompileText(t)
		gj, _ := json.Marshal(got)
		wj, _ := json.Marshal(want)
		switch {
		case !good:
			fail++
			fmt.Printf("FAIL %5dms %s\n", d.Milliseconds(), t)
		case err != nil:
			ok++
			fmt.Printf("NEW  %5dms %s\n      %s\n", d.Milliseconds(), t, gj)
		case string(gj) == string(wj):
			ok++
			same++
			fmt.Printf("SAME %5dms\n", d.Milliseconds())
		default:
			ok++
			diff++
			fmt.Printf("DIFF %5dms %s\n      llm:    %s\n      parser: %s\n", d.Milliseconds(), t, gj, wj)
		}
	}
	fmt.Printf("== %s: n=%d ok=%d same=%d diff=%d fail=%d avg=%v\n", *model, n, ok, same, diff, fail, (total / time.Duration(max(n, 1))).Round(time.Millisecond))
}

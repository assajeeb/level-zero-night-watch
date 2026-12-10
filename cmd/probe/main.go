// Command probe compiles rule texts (one per line on stdin) and prints the result.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"

	"github.com/assajeeb/nightwatch/internal/rules"
)

func main() {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		t := sc.Text()
		if t == "" {
			continue
		}
		c, err := rules.CompileText(t)
		if err != nil {
			fmt.Printf("ERR  %s\n     %v\n", t, err)
			continue
		}
		b, _ := json.Marshal(c)
		fmt.Printf("OK   %s\n     %s\n", t, b)
	}
}

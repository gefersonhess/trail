package main_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// slowServer is the name that makes the test binary a language server whose
// answers about callers take a while.
const slowServer = "gopls"

func serveSlowly() {
	in := bufio.NewReader(os.Stdin)
	for {
		length := 0
		for {
			header, err := in.ReadString('\n')
			if err != nil {
				return
			}
			if strings.TrimSpace(header) == "" {
				break
			}
			_, _ = fmt.Sscanf(header, "Content-Length: %d", &length)
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(in, body); err != nil {
			return
		}
		var req struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
		}
		if json.Unmarshal(body, &req) != nil || req.ID == nil {
			continue
		}
		result := "null"
		switch req.Method {
		case "initialize":
			result = `{"capabilities":{"positionEncoding":"utf-8","callHierarchyProvider":true}}`
		case "textDocument/prepareCallHierarchy":
			time.Sleep(time.Second)
			result = `[{"name":"found"}]`
		case "callHierarchy/incomingCalls":
			result = "[]"
		case "textDocument/hover":
			result = `{"contents":{"kind":"markdown","value":"from the running server"}}`
		}
		answer := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, *req.ID, result)
		fmt.Printf("Content-Length: %d\r\n\r\n%s", len(answer), answer)
	}
}

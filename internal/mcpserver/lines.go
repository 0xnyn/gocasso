package mcpserver

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// lockedWriter lets two writers share an output. Each writes whole lines.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// onlyMessages passes on the lines of in that are messages of JSON-RPC. The SDK
// ends the connection at any other, before it has answered earlier requests. The
// protocol has errors for that, which go to out: -32700 for what is not JSON,
// and -32600 for JSON that is no message.
func onlyMessages(in io.Reader, out io.Writer) io.Reader {
	pr, pw := io.Pipe()
	go func() {
		r := bufio.NewReaderSize(in, 64<<10)
		for {
			line, tooLong, err := readLine(r, mcp.DefaultMaxLineLength)
			code, message := 0, ""
			switch text := bytes.TrimSpace(line); {
			case tooLong:
				code, message = -32600, "Invalid Request: the message is too long"
			case len(text) == 0:
			case !json.Valid(text):
				code, message = -32700, "Parse error: a line of standard input is not JSON"
			case !isMessage(text):
				code, message = -32600, "Invalid Request: not a JSON-RPC 2.0 message"
			default:
				if _, werr := pw.Write(append(text, '\n')); werr != nil {
					return // the server is gone
				}
			}
			if code != 0 {
				// If the client is gone, reading ends too.
				_, _ = fmt.Fprintf(out, `{"jsonrpc":"2.0","id":null,"error":{"code":%d,"message":%q}}`+"\n", code, message)
			}
			if errors.Is(err, io.EOF) {
				_ = pw.Close() // never fails
				return
			}
			if err != nil {
				_ = pw.CloseWithError(err)
				return
			}
		}
	}()
	return pr
}

// isMessage accepts a batch as it is: whether one is allowed depends on the
// version of the protocol, which the SDK knows.
func isMessage(text []byte) bool {
	if text[0] == '[' {
		return true
	}
	var m struct {
		JSONRPC string `json:"jsonrpc"`
	}
	return text[0] == '{' && json.Unmarshal(text, &m) == nil && m.JSONRPC == "2.0"
}

// readLine reads up to the end of a line. Of one that is longer than most it
// keeps nothing.
func readLine(r *bufio.Reader, most int) (line []byte, tooLong bool, err error) {
	for {
		part, err := r.ReadSlice('\n')
		if !tooLong {
			line = append(line, part...)
		}
		if len(line) > most {
			line, tooLong = nil, true
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, tooLong, err
		}
	}
}

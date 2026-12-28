package mcpserver

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

// What is no message gets an error of the protocol, and the server goes on.
func TestForeignLinesDoNotEndTheServer(t *testing.T) {
	t.Parallel()
	in, client := io.Pipe()
	answers, out := io.Pipe()
	done := make(chan error, 1)
	s := newServer(t, nil)
	go func() { done <- s.Run(t.Context(), in, out) }()
	lines := bufio.NewScanner(answers)
	lines.Buffer(nil, 1<<20)
	ask := func(line, want string) {
		t.Helper()
		go func() { _, _ = io.WriteString(client, line+"\n") }()
		if !lines.Scan() {
			t.Fatalf("%.40q: no answer: %v", line, lines.Err())
		}
		var m struct{ JSONRPC string }
		if err := json.Unmarshal(lines.Bytes(), &m); err != nil || m.JSONRPC != "2.0" || !strings.Contains(lines.Text(), want) {
			t.Errorf("%.40q: %.200s, want %s", line, lines.Text(), want)
		}
	}
	ask("not json", `"id":null,"error":{"code":-32700`)
	ask(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`, `"id":1,"result"`)
	ask(`{"a":`, "-32700")
	ask(`42`, "-32600")
	ask(`{"id":3}`, "-32600")
	ask(`{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n\n"+`{"jsonrpc":"2.0","id":2,"method":"ping"}`, `"id":2,"result"`)
	_ = client.Close()
	if err := <-done; err != nil {
		t.Errorf("the server ended with %v", err)
	}
}

func TestReadLine(t *testing.T) {
	t.Parallel()
	r := bufio.NewReaderSize(strings.NewReader("short\n"+strings.Repeat("x", 100)+"\nlast"), 16)
	for _, want := range []string{"short\n", "", "last"} {
		line, tooLong, err := readLine(r, 50)
		if string(line) != want || tooLong != (want == "") || errors.Is(err, io.EOF) != (want == "last") {
			t.Errorf("%q %t %v, want %q", line, tooLong, err, want)
		}
	}
}

package graph

import "testing"

// A graph file that Windows PowerShell wrote is UTF-16 with a byte order mark.
func TestLoadFileEncodings(t *testing.T) {
	t.Parallel()
	const text = `{"aws_lambda_function.f": ["aws_sqs_queue.q"]}`
	utf16 := []byte{0xff, 0xfe}
	for _, c := range []byte(text) {
		utf16 = append(utf16, c, 0)
	}
	for name, data := range map[string][]byte{"UTF-16LE": utf16, "UTF-8 with mark": []byte("\ufeff" + text)} {
		g, err := LoadFile(data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if g.Len() != 2 || !g.Get("aws_lambda_function.f").Contains("aws_sqs_queue.q") {
			t.Errorf("%s: nodes %v", name, g.Keys())
		}
	}
}

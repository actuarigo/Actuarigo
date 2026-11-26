package projection

import (
	"bytes"
	"io"
	"os"
	"testing"
)

func BenchmarkInforceRead(b *testing.B) {
	raw, err := os.ReadFile("../testdata/modelpoints.csv")
	if err != nil {
		b.Fatal(err)
	}
	// 29 records repeated with unique IDs.
	var buf bytes.Buffer
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	buf.Write(lines[0])
	buf.WriteByte('\n')
	for i := 0; i < 2000; i++ {
		for _, l := range lines[1:] {
			buf.WriteString("X")
			buf.WriteString(string(rune('a' + i%26)))
			buf.Write([]byte{byte('0' + i/26%10), byte('0' + i/260%10)})
			buf.Write(l)
			buf.WriteByte('\n')
		}
	}
	data := buf.Bytes()
	l := standardLayout(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r, err := NewInforceReader(bytes.NewReader(data), l)
		if err != nil {
			b.Fatal(err)
		}
		n := 0
		for {
			_, err := r.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				b.Fatal(err)
			}
			n++
		}
	}
}

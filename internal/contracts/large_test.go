package contracts

import (
	"bytes"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"io"
	"net/http"
	"testing"
)

func TestLargeMultipart(t *testing.T) {
	if MaxImport < 128<<20 {
		t.Fatal("large import disabled")
	}
	data := make([]byte, (16<<20)+1)
	copy(data, "\x89PNG\r\n\x1a\n")
	data[len(data)-1] = 7
	body, ct, _, err := assetBody(data)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("POST", "https://example.invalid", body.Reader)
	if body.size <= int64(len(data)) {
		t.Fatal("missing framing length")
	}
	req.Header.Set("Content-Type", ct)
	reader, err := req.MultipartReader()
	if err != nil {
		t.Fatal(err)
	}
	for {
		part, e := reader.NextPart()
		if e != nil {
			t.Fatal(e)
		}
		if part.FormName() == "assetData" {
			got, e := io.ReadAll(part)
			if e != nil || !bytes.Equal(got, data) {
				t.Fatal("corrupt upload")
			}
			break
		}
	}
}

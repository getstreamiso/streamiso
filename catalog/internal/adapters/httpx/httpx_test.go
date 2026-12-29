package httpx

import (
	"strings"
	"testing"
	"time"
)

func TestErrorsHideTheKey(t *testing.T) {
	_, err := Get("http://127.0.0.1:1/3/movie?api_key=s3cret", nil, time.Second, 0)
	if err == nil {
		t.Fatal("a closed port answered")
	}
	if strings.Contains(err.Error(), "s3cret") || !strings.Contains(err.Error(), "127.0.0.1:1") {
		t.Errorf("the error should name the host and not the key: %v", err)
	}
}

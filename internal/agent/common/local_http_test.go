package common

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestLocalHTTPProcessorExit(t *testing.T) {
	for _, result := range []error{nil, errors.New("processor failed")} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		err := RunLocalHTTP(ctx, "127.0.0.1:0", http.NewServeMux(), func(context.Context) error { return result })
		cancel()
		if !errors.Is(err, result) {
			t.Fatal(err)
		}
	}
}
func TestLocalHTTPBindFailureDoesNotStartProcessor(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	err = RunLocalHTTP(context.Background(), listener.Addr().String(), http.NewServeMux(), func(context.Context) error { t.Fatal("processor started without auth"); return nil })
	if err == nil {
		t.Fatal("occupied port accepted")
	}
}

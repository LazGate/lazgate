package web

import (
	"bytes"
	"errors"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPErrorDoesNotExposeCredentials(t *testing.T) {
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	w := httptest.NewRecorder()
	id := PrivateError(w, 500, "Request failed", errors.New("postgres://user:canary@db/app"))
	if strings.Contains(logs.String(), "canary") || !strings.Contains(logs.String(), id) || !strings.Contains(w.Body.String(), id) {
		t.Fatal("error log exposed credentials or lost correlation")
	}
	w = httptest.NewRecorder()
	Error(w, 400, "token=canary")
	if strings.Contains(w.Body.String(), "canary") {
		t.Fatal("HTTP error exposed secret")
	}
}
